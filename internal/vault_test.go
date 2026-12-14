package internal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/vault/api"
	vaulthttp "github.com/hashicorp/vault/http"
	hashivault "github.com/hashicorp/vault/vault"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func createTestVault(t *testing.T) (net.Listener, *api.Client) {
	t.Helper()

	// Create an in-memory, unsealed core (the "backend", if you will).
	core, _, rootToken := hashivault.TestCoreUnsealed(t)

	// Start an HTTP server for the core.
	ln, addr := vaulthttp.TestServer(t, core)

	// Create a client that talks to the server, initially authenticating with
	// the root token.
	conf := api.DefaultConfig()
	conf.Address = addr

	c, err := api.NewClient(conf)

	if assert.NoError(t, err) {
		c.SetToken(rootToken)
		_, err = c.Sys().Health()
		assert.NoError(t, err)
	}

	return ln, c
}

func TestStoreAndGet(t *testing.T) {
	ln, c := createTestVault(t)
	defer func() { _ = ln.Close() }()

	v, err := NewVault(context.Background(), c.Address(), "cubbyhole/", c.Token())
	assert.NoError(t, err)
	secret := "my secret"
	token, err := v.Store(secret, "")
	if assert.NoError(t, err) {
		msg, err := v.Get(token)
		assert.NoError(t, err)
		assert.Equal(t, secret, msg)
	}
}

func TestMsgCanOnlyBeAccessedOnce(t *testing.T) {
	ln, c := createTestVault(t)
	defer func() { _ = ln.Close() }()

	v, err := NewVault(context.Background(), c.Address(), "cubbyhole/", c.Token())
	assert.NoError(t, err)
	secret := "my secret"
	token, err := v.Store(secret, "")
	if assert.NoError(t, err) {
		_, err = v.Get(token)
		assert.NoError(t, err)

		_, err = v.Get(token)
		assert.Error(t, err)
	}
}

// TestNewVaultFailsFastOnUnreachableVault pins the fail-loud boot validation:
// an unreachable Vault or an invalid token must surface as an error from
// NewVault, not as a degraded store that 500s on every later request.
func TestNewVaultFailsFastOnUnreachableVault(t *testing.T) {
	_, err := NewVault(context.Background(), "http://invalid:9999", "secret/", "fake-token")

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "vault connection or token validation failed")
}

// TestStoreWithInvalidAddress exercises the Store error path on a vault
// constructed directly (bypassing NewVault's boot validation).
func TestStoreWithInvalidAddress(t *testing.T) {
	v := vault{address: "http://invalid:9999", prefix: "secret/", token: "fake-token"}

	_, err := v.Store("msg", "1h")

	assert.Error(t, err)
}

// TestIsTerminalTokenError pins the classification used for LookupSelf
// revalidation and capability probes: auth rejections (403/404) mean the
// token is dead and must exit the process, while every other status —
// including a bare 400, which Vault answers for conditions unrelated to
// token death — must keep retrying. Renewal errors have their own classifier.
func TestIsTerminalTokenError(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		terminal bool
	}{
		{"400 not terminal for lookups", &api.ResponseError{StatusCode: 400}, false},
		{"403 auth rejection", &api.ResponseError{StatusCode: 403}, true},
		{"404 unknown token", &api.ResponseError{StatusCode: 404}, true},
		{"503 vault restarting", &api.ResponseError{StatusCode: 503}, false},
		{"500 internal", &api.ResponseError{StatusCode: 500}, false},
		{"transport error", errors.New("connection refused"), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.terminal, isTerminalTokenError(tt.err))
		})
	}
}

// TestIsTerminalRenewalError pins the renewal-specific classification: 403
// and 404 are always terminal; a 400 is terminal only when Vault's response
// body says the lease can no longer be renewed (max TTL / non-renewable) —
// any other 400 body must be retried, not treated as a dead token.
func TestIsTerminalRenewalError(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		terminal bool
	}{
		{"400 lease not renewable (max TTL)", &api.ResponseError{StatusCode: 400, Errors: []string{"lease is not renewable"}}, true},
		{"400 token not renewable", &api.ResponseError{StatusCode: 400, Errors: []string{"token is not renewable"}}, true},
		{"400 unrelated body", &api.ResponseError{StatusCode: 400, Errors: []string{"invalid request"}}, false},
		{"400 empty body", &api.ResponseError{StatusCode: 400}, false},
		{"403 auth rejection", &api.ResponseError{StatusCode: 403}, true},
		{"404 unknown token", &api.ResponseError{StatusCode: 404}, true},
		{"503 vault restarting", &api.ResponseError{StatusCode: 503}, false},
		{"transport error", errors.New("connection refused"), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.terminal, isTerminalRenewalError(tt.err))
		})
	}
}

// TestStoreReturnsWriteError pins that a failed write to Vault surfaces as
// an error from Store: the previous implementation returned the (nil)
// token-creation error on the write-failure branch, so the handler reported
// success with an empty token while nothing was stored.
func TestStoreReturnsWriteError(t *testing.T) {
	ln, c := createTestVault(t)
	defer func() { _ = ln.Close() }()

	// A policy that can create tokens but has no access to the storage
	// prefix: the one-time token created under it inherits these policies
	// and cannot write the message, so the write fails.
	policy := `path "auth/token/create" { capabilities = ["update"] }`
	assert.NoError(t, c.Sys().PutPolicy("creator", policy))
	secret, err := c.Auth().Token().Create(&api.TokenCreateRequest{
		Policies: []string{"creator"},
	})
	if !assert.NoError(t, err) {
		return
	}

	v := vault{address: c.Address(), prefix: "secret/test/", token: secret.Auth.ClientToken}

	token, err := v.Store("my secret", "")

	assert.Error(t, err, "a swallowed write error would report success with an empty token")
	assert.Empty(t, token)
}

// TestRedactTokenFromError pins the error sanitization applied before store errors
// reach the handlers (which log them): Vault transport errors embed the
// request URL, whose path contains the one-time token — in raw and
// percent-encoded form. The wrapper must also preserve the error identity
// (errors.As reaches the underlying *api.ResponseError) so the status code
// keeps feeding the terminal-error classification.
func TestRedactTokenFromError(t *testing.T) {
	err := errors.New(`Get "http://vault:8200/v1/cubbyhole/hvs.SECRET123": dial tcp: connection refused`)

	redacted := redactTokenFromError(err, "hvs.SECRET123")

	assert.Error(t, redacted)
	assert.NotContains(t, redacted.Error(), "hvs.SECRET123")
	assert.Contains(t, redacted.Error(), "REDACTED")
	assert.Contains(t, redacted.Error(), "connection refused")

	// Percent-encoded variant (transport errors may quote the escaped URL).
	escaped := redactTokenFromError(
		errors.New(`Get "http://vault:8200/v1/cubbyhole/hvs.SECRET%2B123": dial tcp: connection refused`),
		"hvs.SECRET+123")
	assert.NotContains(t, escaped.Error(), "hvs.SECRET+123")
	assert.NotContains(t, escaped.Error(), "hvs.SECRET%2B123")

	// Error identity survives the wrapping.
	var respErr *api.ResponseError
	wrapped := redactTokenFromError(
		fmt.Errorf("store failed: %w", &api.ResponseError{StatusCode: 503, Errors: []string{"vault sealed"}}),
		"hvs.X")
	assert.ErrorAs(t, wrapped, &respErr)
	assert.Equal(t, 503, respErr.StatusCode)
}

// TestRevalidateToken pins the revalidation cycle the renewal loop relies
// on after a lease end or a malformed renewal confirmation (both paths now
// route through it instead of exiting on a malformed confirmation): against
// a live Vault it must produce a fresh lookup carrying a proven renewal TTL,
// and a cancelled context must stop it without exiting.
func TestRevalidateToken(t *testing.T) {
	ln, c := createTestVault(t)
	defer func() { _ = ln.Close() }()

	secret, err := c.Auth().Token().Create(&api.TokenCreateRequest{
		Renewable: boolPtr(true),
		TTL:       "1h",
	})
	if !assert.NoError(t, err) {
		return
	}
	v := vault{address: c.Address(), prefix: "secret/test/", token: secret.Auth.ClientToken}
	renewableClient := c
	renewableClient.SetToken(secret.Auth.ClientToken)

	fresh, ok := v.revalidateToken(t.Context(), renewableClient, 100*time.Millisecond)
	assert.True(t, ok, "revalidation against a live Vault must succeed")
	if assert.NotNil(t, fresh) {
		assert.Greater(t, leaseDuration(fresh), 0, "the fresh lookup must carry the proven renewal's TTL")
	}

	// A cancelled context stops the cycle gracefully (no Fatalf).
	stoppedCtx, cancel := context.WithCancel(context.Background())
	cancel()
	_, ok = v.revalidateToken(stoppedCtx, renewableClient, 100*time.Millisecond)
	assert.False(t, ok, "a cancelled context must stop revalidation without exiting")
}

// TestVaultHTTPTimeoutBoundsHangingRequests pins the client-level HTTP
// timeout: a Vault that accepts connections but never answers must not
// block the contextless Store call until the process exits — the request
// fails once the timeout elapses, so the boot self-test goroutine (and any
// request goroutine) terminates on its own.
func TestVaultHTTPTimeoutBoundsHangingRequests(t *testing.T) {
	block := make(chan struct{})
	// hanging.Close waits for outstanding handlers to return, so it must be
	// registered BEFORE close(block): defers run LIFO, the channel closes
	// first, then the server can shut down.
	hanging := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-block // never answer until the test ends
	}))
	defer hanging.Close()
	defer close(block)

	// Inject a small timeout through the vault struct instead of mutating a
	// package var: no global state, safe under parallel tests.
	v := vault{
		address:     hanging.URL,
		prefix:      "secret/test/",
		token:       "hvs.ABCDEFGHIJKLMNOPQRSTUVWX",
		httpTimeout: 200 * time.Millisecond,
	}
	start := time.Now()
	_, err := v.Store("msg", "")
	elapsed := time.Since(start)

	assert.Error(t, err, "a request to a hanging Vault must fail, not block forever")
	assert.Less(t, elapsed, 10*time.Second, "the client timeout must bound the request")
}

// TestTokenTTLSeconds pins the boot ttl validation: a wrong-typed, missing
// or negative ttl must be rejected, not silently turned into "no expiry" —
// leaseDuration alone would return zero for all of them.
func TestTokenTTLSeconds(t *testing.T) {
	tests := []struct {
		name    string
		data    map[string]any
		want    int
		wantErr bool
	}{
		{"float64 ttl", map[string]any{"ttl": float64(60)}, 60, false},
		{"json.Number ttl", map[string]any{"ttl": json.Number("60")}, 60, false},
		{"zero ttl is valid (no expiry)", map[string]any{"ttl": float64(0)}, 0, false},
		{"negative float64 ttl", map[string]any{"ttl": float64(-5)}, 0, true},
		{"negative json.Number ttl", map[string]any{"ttl": json.Number("-5")}, 0, true},
		{"fractional float64 ttl truncates to no-expiry", map[string]any{"ttl": float64(0.5)}, 0, true},
		{"out-of-range float64 ttl overflows", map[string]any{"ttl": float64(1e20)}, 0, true},
		{"out-of-range json.Number ttl overflows", map[string]any{"ttl": json.Number("99999999999")}, 0, true},
		{"string ttl", map[string]any{"ttl": "60s"}, 0, true},
		{"non-numeric json.Number ttl", map[string]any{"ttl": json.Number("abc")}, 0, true},
		{"missing ttl", map[string]any{}, 0, true},
		{"nil lookup", nil, 0, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var lookup *api.Secret
			if tt.data != nil {
				lookup = &api.Secret{Data: tt.data}
			}
			got, err := tokenTTLSeconds(lookup)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestNewVaultRejectsFiniteUseToken pins the num_uses boot validation: a
// token with a finite use count is consumed by the boot probes themselves,
// then lets the server run until requests start failing — it must be
// rejected at boot instead. The service token must have unlimited uses.
func TestNewVaultRejectsFiniteUseToken(t *testing.T) {
	ln, c := createTestVault(t)
	defer func() { _ = ln.Close() }()

	uses := 5
	secret, err := c.Auth().Token().Create(&api.TokenCreateRequest{
		NumUses:   uses,
		Renewable: boolPtr(true),
	})
	if !assert.NoError(t, err) {
		return
	}

	_, err = NewVault(context.Background(), c.Address(), "secret/test/", secret.Auth.ClientToken)

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "finite use count",
		"a finite-use token must be rejected at boot, before the probes consume its uses")
}

// TestValidateBootLookup pins the boot lookup validation: a renewable field
// present with a wrong type must be rejected (a type assertion alone cannot
// tell an omitted field — the legitimate root-token case — from a malformed
// one), num_uses must be a valid non-negative integer when present (a
// finite use count would be consumed by the boot probes themselves), and a
// malformed, negative or non-integral ttl must not read as "no expiry".
func TestValidateBootLookup(t *testing.T) {
	tests := []struct {
		name      string
		data      map[string]any
		renewable bool
		ttl       int
		wantErr   string
	}{
		{
			name: "renewable token with ttl", data: map[string]any{"renewable": true, "ttl": float64(3600)},
			renewable: true, ttl: 3600,
		},
		{
			name: "root-token case: renewable omitted, ttl zero", data: map[string]any{"ttl": float64(0)},
			renewable: false, ttl: 0,
		},
		{
			name: "non-renewable with ttl is rejected", data: map[string]any{"renewable": false, "ttl": float64(60)},
			wantErr: "not renewable and expires",
		},
		{
			name: "renewable field with wrong type", data: map[string]any{"renewable": "false", "ttl": float64(0)},
			wantErr: "malformed renewable field",
		},
		{
			name: "string ttl reads as malformed, not no-expiry", data: map[string]any{"renewable": true, "ttl": "60s"},
			wantErr: "malformed ttl",
		},
		{
			name: "fractional float64 ttl truncates to no-expiry", data: map[string]any{"renewable": true, "ttl": float64(0.5)},
			wantErr: "malformed ttl",
		},
		{
			name: "out-of-range float64 ttl overflows", data: map[string]any{"renewable": true, "ttl": float64(1e20)},
			wantErr: "malformed ttl",
		},
		{
			name: "negative ttl", data: map[string]any{"renewable": true, "ttl": float64(-1)},
			wantErr: "malformed ttl value -1",
		},
		{
			name: "finite use count", data: map[string]any{"renewable": true, "ttl": float64(3600), "num_uses": float64(5)},
			wantErr: "finite use count",
		},
		{
			name: "num_uses with wrong type", data: map[string]any{"renewable": true, "ttl": float64(3600), "num_uses": "5"},
			wantErr: "malformed num_uses",
		},
		{
			name: "num_uses with malformed json.Number", data: map[string]any{"renewable": true, "ttl": float64(3600), "num_uses": json.Number("abc")},
			wantErr: "malformed num_uses",
		},
		{
			name: "num_uses absent is tolerated", data: map[string]any{"renewable": true, "ttl": float64(3600)},
			renewable: true, ttl: 3600,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			renewable, ttl, err := validateBootLookup(&api.Secret{Data: tt.data})
			if tt.wantErr != "" {
				assert.ErrorContains(t, err, tt.wantErr)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.renewable, renewable)
			assert.Equal(t, tt.ttl, ttl)
		})
	}
}

// TestMalformedRenewalConfirmation pins the malformed-confirmation guard:
// RenewCh carries a pointer, so a closed channel or a malformed Vault
// response can deliver a nil output, nil secret or nil auth — each must be
// classified as malformed (and routed to revalidation) instead of
// dereferenced, and a zero lease duration counts as malformed too.
func TestMalformedRenewalConfirmation(t *testing.T) {
	assert.True(t, malformedRenewalConfirmation(nil), "nil output (closed channel) must be malformed")
	assert.True(t, malformedRenewalConfirmation(&api.RenewOutput{}), "nil secret must be malformed")
	assert.True(t, malformedRenewalConfirmation(&api.RenewOutput{Secret: &api.Secret{}}), "nil auth must be malformed")
	assert.True(t, malformedRenewalConfirmation(&api.RenewOutput{Secret: &api.Secret{
		Auth: &api.SecretAuth{LeaseDuration: 0}}}), "zero lease duration must be malformed")
	assert.False(t, malformedRenewalConfirmation(&api.RenewOutput{Secret: &api.Secret{
		Auth: &api.SecretAuth{LeaseDuration: 3600}}}), "a confirmed renewal with a duration is well-formed")
}

// TestRevalidateTokenRetriesMalformedResponses pins the non-terminal
// treatment of malformed Vault responses during revalidation: a 200 with an
// empty body (lookup or renewal) is transient metadata damage, retried with
// backoff — not a log.Fatalf, which would sever in-flight one-time reads.
// A regression to Fatalf kills the whole test binary, failing loudly here.
func TestRevalidateTokenRetriesMalformedResponses(t *testing.T) {
	// A Vault that always answers 200 with an empty JSON object: the lookup
	// succeeds but yields no data, and a renewable token can never be proven.
	malformed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{}"))
	}))
	defer malformed.Close()

	conf := api.DefaultConfig()
	conf.Address = malformed.URL
	conf.HttpClient = &http.Client{Timeout: 2 * time.Second}
	c, err := api.NewClient(conf)
	if !assert.NoError(t, err) {
		return
	}
	c.SetToken("hvs.ABCDEFGHIJKLMNOPQRSTUVWX")

	v := vault{address: malformed.URL, prefix: "secret/test/", token: c.Token()}

	// The cycle must keep retrying until the context is cancelled — a
	// bounded wait proves no exit happened (Fatalf would end the test
	// binary before the deadline expires).
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	fresh, ok := v.revalidateToken(ctx, c, 50*time.Millisecond)

	assert.False(t, ok, "the cancelled context must stop the retry cycle")
	assert.Nil(t, fresh, "no fresh lookup can be proven against a malformed Vault")
}

// TestNewVaultFailsWhenCapabilitiesMissing pins the boot capability check:
// LookupSelf only proves authentication; a token that can create one-time
// tokens but cannot write the storage prefix must fail at boot (fail-loud)
// instead of starting a service that 500s on every secret operation.
func TestNewVaultFailsWhenCapabilitiesMissing(t *testing.T) {
	ln, c := createTestVault(t)
	defer func() { _ = ln.Close() }()

	policy := `path "auth/token/create" { capabilities = ["update"] }`
	assert.NoError(t, c.Sys().PutPolicy("creator", policy))
	// Renewable: a finite non-renewable token is rejected earlier at boot
	// (no lease monitoring possible), which would mask the self-test gap.
	secret, err := c.Auth().Token().Create(&api.TokenCreateRequest{
		Policies:  []string{"creator"},
		Renewable: boolPtr(true),
	})
	if !assert.NoError(t, err) {
		return
	}

	_, err = NewVault(context.Background(), c.Address(), "secret/test/", secret.Auth.ClientToken)

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "boot self-test failed")
}

func TestNewVaultWithDeploymentPolicy(t *testing.T) {
	ln, c := createTestVault(t)
	defer func() { _ = ln.Close() }()

	const policyName = "sup3rs3cretmes5age"
	policy, err := os.ReadFile("../deploy/vault-policy.hcl")
	require.NoError(t, err)
	require.NoError(t, c.Sys().PutPolicy(policyName, string(policy)))
	secret, err := c.Auth().Token().Create(&api.TokenCreateRequest{
		Policies: []string{policyName, "default"},
		Period:   "720h",
		NoParent: true,
	})
	require.NoError(t, err)
	serviceToken := secret.Auth.ClientToken
	t.Setenv(api.EnvVaultToken, serviceToken)

	v, err := NewVault(t.Context(), c.Address(), "cubbyhole/", "")
	require.NoError(t, err)

	// The store continues to use and guard the token resolved during boot.
	t.Setenv(api.EnvVaultToken, "replacement-token")
	_, err = v.Get(serviceToken)
	require.ErrorIs(t, err, errServiceTokenSubmitted)
	assert.NotContains(t, err.Error(), serviceToken)
	token, err := v.Store("round trip", "")
	require.NoError(t, err)
	msg, err := v.Get(token)
	require.NoError(t, err)
	assert.Equal(t, "round trip", msg)
	_, err = v.Get(token)
	assert.Error(t, err)
}

// TestStoreCreatesDefaultOnlyOneTimeToken pins the policies of the token handed
// to a message recipient. Under a non-root service token, Vault children inherit
// the parent's policies unless the request names them, so the recipient would
// otherwise inherit auth/token/create and could mint further tokens, defeating
// the two-use guarantee.
func TestStoreCreatesDefaultOnlyOneTimeToken(t *testing.T) {
	ln, c := createTestVault(t)
	defer func() { _ = ln.Close() }()

	policy, err := os.ReadFile("../deploy/vault-policy.hcl")
	require.NoError(t, err)
	require.NoError(t, c.Sys().PutPolicy("sup3rs3cretmes5age", string(policy)))

	// Same shape as the documented service token: dedicated policy + default.
	parent, err := c.Auth().Token().Create(&api.TokenCreateRequest{
		Policies: []string{"sup3rs3cretmes5age", "default"},
		Period:   "720h",
		NoParent: true,
	})
	require.NoError(t, err)

	v, err := NewVault(t.Context(), c.Address(), "cubbyhole/", parent.Auth.ClientToken)
	require.NoError(t, err)

	token, err := v.Store("pinned", "")
	require.NoError(t, err)

	// Inspect the one-time token as an administrator: only the stock default
	// policy (cubbyhole access), never the service policy. Looking it up with
	// the token itself would spend one of its two uses.
	lookup, err := c.Auth().Token().Lookup(token)
	require.NoError(t, err)
	assert.Equal(t, []interface{}{"default"}, lookup.Data["policies"])

	// The token still carries the message exactly once.
	msg, err := v.Get(token)
	require.NoError(t, err)
	assert.Equal(t, "pinned", msg)
	_, err = v.Get(token)
	assert.Error(t, err)
}

// TestStoreUsesConfiguredChildTokenPolicies pins the custom-prefix path: a
// storage-only policy (no auth/token/create) reaches the one-time tokens, so
// writes outside cubbyhole keep working without restoring policy inheritance.
func TestStoreUsesConfiguredChildTokenPolicies(t *testing.T) {
	ln, c := createTestVault(t)
	defer func() { _ = ln.Close() }()

	require.NoError(t, c.Sys().PutPolicy("ssm-storage", `
path "secret/test/*" { capabilities = ["create", "read", "update"] }`))
	policy, err := os.ReadFile("../deploy/vault-policy.hcl")
	require.NoError(t, err)
	require.NoError(t, c.Sys().PutPolicy("sup3rs3cretmes5age", string(policy)))

	parent, err := c.Auth().Token().Create(&api.TokenCreateRequest{
		Policies: []string{"sup3rs3cretmes5age", "ssm-storage", "default"},
		Period:   "720h",
		NoParent: true,
	})
	require.NoError(t, err)

	v, err := NewVault(t.Context(), c.Address(), "secret/test/", parent.Auth.ClientToken, "ssm-storage")
	require.NoError(t, err)

	token, err := v.Store("custom prefix", "")
	require.NoError(t, err)

	lookup, err := c.Auth().Token().Lookup(token)
	require.NoError(t, err)
	assert.ElementsMatch(t, []interface{}{"default", "ssm-storage"}, lookup.Data["policies"])

	// The storage policy must not grant token creation. Query as the admin:
	// asking with the one-time token itself would spend its remaining use.
	caps, err := c.Sys().Capabilities(token, "auth/token/create")
	require.NoError(t, err)
	assert.NotContains(t, caps, "update")

	msg, err := v.Get(token)
	require.NoError(t, err)
	assert.Equal(t, "custom prefix", msg)
}

func TestVaultConcurrentCredentials(t *testing.T) {
	ln, c := createTestVault(t)
	t.Cleanup(func() { _ = ln.Close() })

	// Exercise the boot-time explicit-address override with a different
	// agent address, including later clients that reuse the connection pool.
	t.Setenv(api.EnvVaultAgentAddr, "http://127.0.0.1:1")
	serviceToken, err := c.Auth().Token().Create(&api.TokenCreateRequest{
		Lease:     "60s",
		Renewable: boolPtr(true),
		Period:    "60s",
	})
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	store, err := NewVault(ctx, c.Address(), "cubbyhole/", serviceToken.Auth.ClientToken)
	require.NoError(t, err)

	var workers sync.WaitGroup
	for i := range 24 {
		workers.Go(func() {
			message := fmt.Sprintf("disposable message %d", i)
			token, err := store.Store(message, "5m")
			if !assert.NoError(t, err) {
				return
			}
			got, err := store.Get(token)
			assert.NoError(t, err)
			assert.True(t, got == message, "read returned a different secret")
		})
	}
	workers.Go(func() {
		client, err := store.newVaultClient()
		if !assert.NoError(t, err) {
			return
		}
		_, err = client.Auth().Token().RenewSelfWithContext(ctx, 0)
		assert.NoError(t, err)
	})
	workers.Wait()

	token, err := store.Store("disposable replay check", "5m")
	require.NoError(t, err)
	var successes atomic.Int64
	for range 24 {
		workers.Go(func() {
			got, err := store.Get(token)
			if err == nil {
				assert.True(t, got == "disposable replay check")
				successes.Add(1)
			}
		})
	}
	workers.Wait()
	require.EqualValues(t, 1, successes.Load())
	_, err = store.Get(serviceToken.Auth.ClientToken)
	require.ErrorIs(t, err, errServiceTokenSubmitted)
}

// TestRenewTokenStopsOnContextCancel pins the shutdown path of the renewal
// lifecycle: with a renewable token whose watcher is running, cancelling the
// context must stop the watcher and make renewToken return (no deadlock, no
// leaked watcher). A regression to the old defects — synchronously blocking
// Start() or a dead-watcher select — would hang here until the test timeout.
func TestRenewTokenStopsOnContextCancel(t *testing.T) {
	ln, c := createTestVault(t)
	defer func() { _ = ln.Close() }()

	// Renewable token with a short lease so the watcher is live and
	// scheduling renewals while we wait for cancellation.
	secret, err := c.Auth().Token().Create(&api.TokenCreateRequest{
		Lease:     "60s",
		Renewable: boolPtr(true),
		Period:    "60s",
	})
	if !assert.NoError(t, err) {
		return
	}

	renewableClient, err := c.Clone()
	if !assert.NoError(t, err) {
		return
	}
	renewableClient.SetToken(secret.Auth.ClientToken)
	lookup, err := renewableClient.Auth().Token().LookupSelfWithContext(context.Background())
	if !assert.NoError(t, err) {
		return
	}
	if assert.True(t, lookup.Data["renewable"].(bool)) {
		assert.NotZero(t, leaseDuration(lookup), "LookupSelf must report a TTL to seed the watcher")
	}

	v := vault{address: c.Address(), prefix: "secret/test/", token: secret.Auth.ClientToken}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	done := make(chan struct{})
	go func() {
		v.renewToken(ctx, renewableClient, lookup)
		close(done)
	}()

	select {
	case <-done:
		// renewToken returned promptly on cancellation.
	case <-time.After(5 * time.Second):
		assert.Fail(t, "renewToken did not return on context cancellation")
	}
}

func boolPtr(b bool) *bool { return &b }

// TestNewVaultFailsWhenRenewSelfDenied pins the functional renewal check:
// a renewable token that cannot renew itself (renew-self denied, e.g. no
// default policy) must fail at boot — the lifetime watcher would otherwise
// silently convert the denial into a non-renewable countdown and the
// service would die at lease end instead of failing loudly.
func TestNewVaultFailsWhenRenewSelfDenied(t *testing.T) {
	ln, c := createTestVault(t)
	defer func() { _ = ln.Close() }()

	// The service token must carry the default policy (one-time tokens request
	// it), so deny renew-self by overriding the test Vault's built-in default:
	// it keeps lookup, token creation and storage access but not renew-self.
	policy := `
path "auth/token/lookup-self" { capabilities = ["read"] }
path "auth/token/create" { capabilities = ["update"] }
path "secret/test/*" { capabilities = ["create", "read", "update"] }`
	assert.NoError(t, c.Sys().PutPolicy("default", policy))
	secret, err := c.Auth().Token().Create(&api.TokenCreateRequest{
		Policies:  []string{"default"},
		TTL:       "60s",
		Renewable: boolPtr(true),
	})
	if !assert.NoError(t, err) {
		return
	}

	_, err = NewVault(context.Background(), c.Address(), "secret/test/", secret.Auth.ClientToken)

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "cannot renew itself")
}

// TestNewVaultRejectsFiniteNonRenewableToken pins the boot rejection of a
// finite non-renewable token: it would silently expire under the running
// server with no lease monitoring to catch it.
func TestNewVaultRejectsFiniteNonRenewableToken(t *testing.T) {
	ln, c := createTestVault(t)
	defer func() { _ = ln.Close() }()

	secret, err := c.Auth().Token().Create(&api.TokenCreateRequest{
		TTL:             "60s",
		Lease:           "60s",
		Renewable:       boolPtr(false),
		NoDefaultPolicy: true,
	})
	if !assert.NoError(t, err) {
		return
	}

	_, err = NewVault(context.Background(), c.Address(), "secret/test/", secret.Auth.ClientToken)

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not renewable and expires")
}

// TestTokenFromCreateResponse pins the malformed-response guard on the
// token-create path: ParseSecret can return (nil, nil) for an empty body,
// and dereferencing s.Auth.ClientToken would panic instead of returning the
// intended boot-validation error.
func TestTokenFromCreateResponse(t *testing.T) {
	tests := []struct {
		name    string
		secret  *api.Secret
		wantTok string
		wantErr bool
	}{
		{"nil response", nil, "", true},
		{"empty auth", &api.Secret{}, "", true},
		{"empty token value", &api.Secret{Auth: &api.SecretAuth{}}, "", true},
		{"valid", &api.Secret{Auth: &api.SecretAuth{ClientToken: "hvs.abc"}}, "hvs.abc", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tok, err := tokenFromCreateResponse(tt.secret)
			if tt.wantErr {
				assert.Error(t, err)
				assert.Empty(t, tok)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.wantTok, tok)
		})
	}
}

func TestGetSecretWithServiceTokenMatchesNotFoundWireResponse(t *testing.T) {
	// Matches tokenRegex, so the request passes format validation and
	// reaches the store.
	const serviceToken = "hvs.CABAAAAAAQAAAAAAAAAASVCT"
	const unknownToken = "hvs.CABAAAAAAQAAAAAAAAAAUNKN"
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"errors":["permission denied"]}`))
	}))
	t.Cleanup(srv.Close)

	store := vault{address: srv.URL, prefix: "cubbyhole/", token: serviceToken}
	server := NewServer(conf{
		HttpBindingAddress: ":8080",
		VaultPrefix:        "cubbyhole/",
		AllowedOrigins:     []string{"*"},
	}, NewSecretHandlers(store))

	send := func(req *http.Request) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		server.handler().ServeHTTP(rec, req)
		return rec
	}

	svc := send(httptest.NewRequest(http.MethodGet, "/secret?token="+serviceToken, nil))
	postedServiceToken := send(newRedeemRequest(t, "/secret/redeem", serviceToken))
	assert.Zero(t, calls.Load(), "the service token must not reach Vault")

	unknown := send(httptest.NewRequest(http.MethodGet, "/secret?token="+unknownToken, nil))
	postedUnknownToken := send(newRedeemRequest(t, "/secret/redeem", unknownToken))
	assert.Equal(t, int32(2), calls.Load(), "an ordinary token must reach Vault via each endpoint")

	const wantBody = "{\"message\":\"secret not found or already consumed\"}\n"
	assert.Equal(t, http.StatusNotFound, svc.Code)
	assert.Equal(t, wantBody, svc.Body.String())
	assert.Equal(t, unknown.Code, svc.Code)
	assert.Equal(t, unknown.Body.String(), svc.Body.String())
	assert.Equal(t, unknown.Header().Get(echo.HeaderContentType), svc.Header().Get(echo.HeaderContentType))
	for _, rec := range []*httptest.ResponseRecorder{postedServiceToken, postedUnknownToken} {
		assert.Equal(t, http.StatusNotFound, rec.Code)
		assert.Equal(t, wantBody, rec.Body.String())
		assert.Equal(t, unknown.Header().Get(echo.HeaderContentType), rec.Header().Get(echo.HeaderContentType))
		assert.Equal(t, "no-store", rec.Header().Get(echo.HeaderCacheControl))
	}
}

// TestTokenSecurityWarnings pins the warning classification and that no
// message ever carries the token value.
func TestTokenSecurityWarnings(t *testing.T) {
	lookup := func(policies interface{}) *api.Secret {
		return &api.Secret{Data: map[string]interface{}{"policies": policies}}
	}
	tests := []struct {
		name     string
		token    string
		lookup   *api.Secret
		wantRoot bool
		wantDev  bool
	}{
		{"root policy", "hvs.RANDOMTOKEN00000000000000", lookup([]interface{}{"root"}), true, false},
		{"root policy as []string", "hvs.RANDOMTOKEN00000000000000", lookup([]string{"default", "root"}), true, false},
		{"dev default supersecret", "supersecret", lookup([]interface{}{"default"}), false, true},
		{"dev default root", "root", lookup([]interface{}{"default"}), false, true},
		{"dev default dev-only-token", "dev-only-token", lookup([]interface{}{"default"}), false, true},
		{"dev default with root policy", "supersecret", lookup([]interface{}{"root"}), true, true},
		{"least-privilege token", "hvs.RANDOMTOKEN00000000000000", lookup([]interface{}{"default", "supersecretmessage"}), false, false},
		{"prefix of a dev default is not a match", "supersecre", lookup(nil), false, false},
		{"nil lookup", "hvs.RANDOMTOKEN00000000000000", nil, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			warnings := tokenSecurityWarnings(tt.token, tt.lookup)
			joined := strings.Join(warnings, "\n")
			assert.Equal(t, tt.wantRoot, strings.Contains(joined, "root policy"))
			assert.Equal(t, tt.wantDev, strings.Contains(joined, "dev-mode default"))
			for _, w := range warnings {
				assert.NotContains(t, w, tt.token, "warnings must never contain the token")
			}
		})
	}
}

func TestNewVaultTokenWarnings(t *testing.T) {
	ln, c := createTestVault(t)
	defer func() { _ = ln.Close() }()

	policy := `
path "auth/token/create" { capabilities = ["update"] }
path "secret/test/*" { capabilities = ["create", "read", "update"] }`
	require.NoError(t, c.Sys().PutPolicy("worker", policy))

	for _, tt := range []struct {
		name    string
		root    bool
		tokenID string
		wantDev bool
	}{
		{name: "root", root: true},
		{name: "dev default", tokenID: "supersecret", wantDev: true},
		{name: "least privilege"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			token := c.Token()
			if !tt.root {
				secret, err := c.Auth().Token().Create(&api.TokenCreateRequest{
					ID:        tt.tokenID,
					Policies:  []string{"worker"},
					Renewable: boolPtr(true),
				})
				require.NoError(t, err)
				token = secret.Auth.ClientToken
			}

			var logs bytes.Buffer
			previous := log.Writer()
			log.SetOutput(&logs)
			_, err := NewVault(t.Context(), c.Address(), "cubbyhole/", token)
			log.SetOutput(previous)
			require.NoError(t, err)

			out := logs.String()
			assert.Equal(t, tt.root, strings.Contains(out, "warning: the configured VAULT_TOKEN has the root policy"))
			assert.Equal(t, tt.root, strings.Contains(out, "deploy/vault-policy.hcl"))
			assert.Equal(t, tt.wantDev, strings.Contains(out, "warning: the configured VAULT_TOKEN matches a well-known Vault dev-mode default"))
			assert.NotContains(t, out, token)
		})
	}
}

// TestNewVaultExplicitAddressOverridesUnixAgentAddr pins the SDK behavior
// the shared client config relies on: an explicit Vault address replaces a
// unix:// VAULT_AGENT_ADDR for the boot client and every reused client, and
// the transport switches back from the Unix dialer.
func TestNewVaultExplicitAddressOverridesUnixAgentAddr(t *testing.T) {
	ln, c := createTestVault(t)
	t.Cleanup(func() { _ = ln.Close() })
	t.Setenv(api.EnvVaultAgentAddr, "unix:///tmp/vault-agent-does-not-exist.sock")

	store, err := NewVault(t.Context(), c.Address(), "cubbyhole/", c.Token())
	require.NoError(t, err)

	token, err := store.Store("message", "5m")
	require.NoError(t, err)
	msg, err := store.Get(token)
	require.NoError(t, err)
	assert.Equal(t, "message", msg)
}

// TestUnixSocketClientsUseDedicatedTransports pins that unix:// vault
// clients never share an HTTP transport: building a second client must not
// redirect an existing client's dialer to the other socket.
func TestUnixSocketClientsUseDedicatedTransports(t *testing.T) {
	listener := func(t *testing.T, name, reply string) string {
		t.Helper()
		socket := filepath.Join(t.TempDir(), name)
		ln, err := net.Listen("unix", socket)
		require.NoError(t, err)
		server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"data":{"msg":"`+reply+`"}}`)
		})}
		go func() { _ = server.Serve(ln) }()
		t.Cleanup(func() { _ = server.Close() })
		return "unix://" + socket
	}
	addressA := listener(t, "a.sock", "A")
	addressB := listener(t, "b.sock", "B")

	t.Setenv(api.EnvVaultAddress, "")
	t.Setenv(api.EnvVaultAgentAddr, "")
	storeA := vault{address: addressA, prefix: "cubbyhole/", token: "token-a"}
	storeB := vault{address: addressB, prefix: "cubbyhole/", token: "token-b"}
	// Unix addresses keep clientConfig nil, so each client is built from a
	// fresh api.DefaultConfig().
	require.Nil(t, storeA.clientConfig)

	clientA, err := storeA.newVaultClient()
	require.NoError(t, err)
	secretA, err := clientA.Logical().Read("probe")
	require.NoError(t, err)
	require.Equal(t, "A", secretA.Data["msg"])

	clientB, err := storeB.newVaultClient()
	require.NoError(t, err)
	secretB, err := clientB.Logical().Read("probe")
	require.NoError(t, err)
	require.Equal(t, "B", secretB.Data["msg"])

	// The earlier client must still reach its own socket.
	secretA, err = clientA.Logical().Read("probe")
	require.NoError(t, err)
	assert.Equal(t, "A", secretA.Data["msg"])
}
