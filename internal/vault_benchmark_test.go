package internal

import (
	"context"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	vaulthttp "github.com/hashicorp/vault/http"
	"github.com/hashicorp/vault/internalshared/configutil"
	hashivault "github.com/hashicorp/vault/vault"
	"github.com/stretchr/testify/require"
)

// Run with go test ./internal -run '^$' -bench '^BenchmarkVault$' -benchmem.
// This exercises the application storage path against a disposable Vault over
// loopback. It bypasses the application's HTTP middleware and rate limits.
func BenchmarkVault(b *testing.B) {
	attachment := base64.StdEncoding.EncodeToString(make([]byte, 256<<10))
	for _, payload := range []struct {
		name string
		text string
	}{
		{"text", "benchmark message"},
		{"attachment-256KiB", attachment},
	} {
		for _, read := range []bool{false, true} {
			operation := "create"
			if read {
				operation = "read"
			}
			for _, clients := range []int{1, 10, 50, 100} {
				b.Run(fmt.Sprintf("%s/%s/clients=%d", payload.name, operation, clients), func(b *testing.B) {
					benchmarkVaultOperation(b, payload.text, read, clients)
				})
			}
		}
	}
}

func benchmarkVaultOperation(b *testing.B, message string, read bool, clients int) {
	core, _, rootToken := hashivault.TestCoreUnsealed(b)
	server := httptest.NewUnstartedServer(vaulthttp.Handler.Handler(&hashivault.HandlerProperties{
		Core:           core,
		ListenerConfig: &configutil.Listener{Address: "127.0.0.1"},
	}))
	var connections atomic.Int64
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connections.Add(1)
		}
	}
	server.Start()
	b.Cleanup(server.Close)

	ctx, cancel := context.WithCancel(context.Background())
	b.Cleanup(cancel)
	store, err := NewVault(ctx, server.URL, "secret/benchmark/", rootToken)
	require.NoError(b, err)

	// Give each timed read its own token. Setup and boot traffic are excluded
	// from timing, allocations and connection counts.
	var tokens []string
	if read {
		tokens = make([]string, b.N)
		runVaultBenchmarkClients(b.N, clients, func(i int) {
			token, err := store.Store(message, "5m")
			if err != nil {
				b.Error("failed to prepare a disposable Vault token")
				return
			}
			tokens[i] = token
		})
		if b.Failed() {
			return
		}
	}

	samples := make([]time.Duration, b.N)
	var failures atomic.Int64
	previousConnections := connections.Load()
	b.ReportAllocs()
	b.ResetTimer()
	runVaultBenchmarkClients(b.N, clients, func(i int) {
		start := time.Now()
		if read {
			got, err := store.Get(tokens[i])
			samples[i] = time.Since(start)
			if err != nil || got != message {
				failures.Add(1)
			}
		} else {
			_, err := store.Store(message, "5m")
			samples[i] = time.Since(start)
			if err != nil {
				failures.Add(1)
			}
		}
	})
	b.StopTimer()

	slices.Sort(samples)
	b.ReportMetric(float64(samples[(len(samples)-1)/2].Microseconds()), "p50-us/op")
	b.ReportMetric(float64(samples[(len(samples)-1)*95/100].Microseconds()), "p95-us/op")
	b.ReportMetric(float64(connections.Load()-previousConnections)/float64(b.N), "new-conns/op")
	b.ReportMetric(float64(failures.Load())/float64(b.N), "errors/op")
	if failures.Load() != 0 {
		b.Errorf("%d Vault operations failed", failures.Load())
	}
}

func runVaultBenchmarkClients(operations, clients int, operation func(int)) {
	var workers sync.WaitGroup
	for client := range min(operations, clients) {
		workers.Go(func() {
			for i := client; i < operations; i += clients {
				operation(i)
			}
		})
	}
	workers.Wait()
}
