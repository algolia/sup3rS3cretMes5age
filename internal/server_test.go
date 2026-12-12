package internal

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	gommonlog "github.com/labstack/gommon/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/acme/autocert"
)

func TestNewServer(t *testing.T) {
	cnf := conf{
		HttpBindingAddress: ":8080",
		VaultPrefix:        "cubbyhole/",
		AllowedOrigins:     []string{"*"},
	}
	handlers := NewSecretHandlers(&FakeSecretMsgStorer{})

	server := NewServer(cnf, handlers)

	assert.NotNil(t, server)
	assert.NotNil(t, server.echo)
	assert.NotNil(t, server.handlers)
	assert.Equal(t, cnf.HttpBindingAddress, server.config.HttpBindingAddress)
}

func TestServerHandler(t *testing.T) {
	cnf := conf{
		HttpBindingAddress: ":8080",
		VaultPrefix:        "cubbyhole/",
		AllowedOrigins:     []string{"*"},
	}
	handlers := NewSecretHandlers(&FakeSecretMsgStorer{})
	server := NewServer(cnf, handlers)

	// Test health endpoint
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	server.handler().ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "OK", rec.Body.String())
}

func TestServerRoutesRegistered(t *testing.T) {
	cnf := conf{
		HttpBindingAddress: ":8080",
		VaultPrefix:        "cubbyhole/",
		AllowedOrigins:     []string{"*"},
	}
	handlers := NewSecretHandlers(&FakeSecretMsgStorer{})
	server := NewServer(cnf, handlers)

	routes := server.echo.Routes()
	assert.NotEmpty(t, routes)

	// Verify key routes exist
	routeMap := make(map[string]bool)
	for _, route := range routes {
		key := route.Method + " " + route.Path
		routeMap[key] = true
	}

	assert.True(t, routeMap["POST /secret"], "POST /secret should be registered")
	assert.True(t, routeMap["GET /secret"], "GET /secret should be registered")
	assert.True(t, routeMap["GET /health"] || routeMap["POST /health"], "/health should be registered")
	assert.True(t, routeMap["GET /"], "GET / should be registered")
}

func TestServerWithMiddlewares(t *testing.T) {
	cnf := conf{
		HttpBindingAddress: ":8080",
		VaultPrefix:        "cubbyhole/",
		AllowedOrigins:     []string{"http://localhost:3000"},
	}
	handlers := NewSecretHandlers(&FakeSecretMsgStorer{})
	server := NewServer(cnf, handlers)

	// Test CORS middleware
	req := httptest.NewRequest(http.MethodOptions, "/secret", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	req.Header.Set("Access-Control-Request-Method", "POST")
	rec := httptest.NewRecorder()
	server.handler().ServeHTTP(rec, req)

	assert.Equal(t, "http://localhost:3000", rec.Header().Get("Access-Control-Allow-Origin"))
}

func TestServerSecurityHeaders(t *testing.T) {
	cnf := conf{
		HttpBindingAddress: ":8080",
		VaultPrefix:        "cubbyhole/",
		AllowedOrigins:     []string{"*"},
	}
	handlers := NewSecretHandlers(&FakeSecretMsgStorer{})
	server := NewServer(cnf, handlers)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	server.handler().ServeHTTP(rec, req)

	// Verify security headers
	assert.Equal(t, "1; mode=block", rec.Header().Get("X-XSS-Protection"))
	assert.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))
	assert.Equal(t, "DENY", rec.Header().Get("X-Frame-Options"))
	assert.Contains(t, rec.Header().Get("Content-Security-Policy"), "default-src 'self'")
	// The CSP must not allow inline styles: the pages carry no <style>
	// elements or style attributes (initial hidden state lives in the
	// stylesheet's .hidden utility), so permitting them would only widen
	// the injection surface.
	assert.NotContains(t, rec.Header().Get("Content-Security-Policy"), "unsafe-inline")
}

// TestAccessLogRedactsTokens pins the access-log redaction: one-time Vault
// tokens must never reach the logs — a logged token is a second copy of the
// secret, readable before the first retrieval. Non-token query parameters
// must survive for debugging context.
func TestAccessLogRedactsTokens(t *testing.T) {
	var logBuf bytes.Buffer
	cnf := conf{
		HttpBindingAddress: ":8080",
		VaultPrefix:        "cubbyhole/",
		AllowedOrigins:     []string{"*"},
	}
	handlers := NewSecretHandlers(&FakeSecretMsgStorer{})
	server := NewServer(cnf, handlers)
	server.echo.Logger.SetOutput(&logBuf)

	token := "hvs.CABAAAAAAQAAAAAAAAAABBBBCCCCDDDDEEEE"
	req := httptest.NewRequest(http.MethodGet,
		"/secret?token="+token+"&lang=fr&filename=report.pdf&filetoken=hvs.SECOND", nil)
	rec := httptest.NewRecorder()
	server.handler().ServeHTTP(rec, req)

	logged := logBuf.String()
	assert.Contains(t, logged, "token=REDACTED", "token value must be redacted")
	assert.Contains(t, logged, "filetoken=REDACTED", "filetoken value must be redacted")
	assert.NotContains(t, logged, token, "the raw one-time token must never reach the logs")
	assert.NotContains(t, logged, "hvs.SECOND", "the raw file token must never reach the logs")
	assert.Contains(t, logged, "lang=fr", "non-token parameters must survive")
	assert.Contains(t, logged, "filename=report.pdf", "non-token parameters must survive")
}

func TestRedactTokens(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"no query parameters stays untouched", "/msg", "/msg"},
		{"non-token parameters stay untouched", "/msg?lang=fr&ttl=48h", "/msg?lang=fr&ttl=48h"},
		{"token value redacted", "/secret?token=hvs.abc&lang=fr", "/secret?lang=fr&token=REDACTED"},
		{"filetoken value redacted", "/getmsg?token=hvs.a&filetoken=hvs.b&filename=f.pdf",
			"/getmsg?filename=f.pdf&filetoken=REDACTED&token=REDACTED"},
		{"param name matching is case-insensitive", "/secret?Token=hvs.abc", "/secret?Token=REDACTED"},
		// A control character makes url.Parse fail outright; the query must
		// be dropped rather than logged unredacted (it carries a token here).
		{"unparseable URI drops the query, path kept", "/msg?token=hvs.AAA\x00", "/msg"},
		// u.Query() silently discards a pair whose value has an invalid %
		// escape; the raw query must still not reach the log with a token.
		{"malformed query value drops the query", "/msg?token=hvs.secret%ZZ", "/msg"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, redactTokens(tt.input))
		})
	}
}

func TestServerRedirect(t *testing.T) {
	cnf := conf{
		HttpBindingAddress: ":8080",
		VaultPrefix:        "cubbyhole/",
		AllowedOrigins:     []string{"*"},
	}
	handlers := NewSecretHandlers(&FakeSecretMsgStorer{})
	server := NewServer(cnf, handlers)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	server.handler().ServeHTTP(rec, req)

	assert.Equal(t, http.StatusPermanentRedirect, rec.Code)
	assert.Equal(t, "/msg", rec.Header().Get("Location"))
}

func TestServerWithTLSAutoDomain(t *testing.T) {
	cnf := conf{
		HttpBindingAddress: ":8080",
		TLSAutoDomain:      "example.com",
		VaultPrefix:        "cubbyhole/",
		AllowedOrigins:     []string{"*"},
	}
	handlers := NewSecretHandlers(&FakeSecretMsgStorer{})
	server := NewServer(cnf, handlers)

	assert.NotNil(t, server)
	// Verify TLS domain is configured (checking the pointer to avoid copylocks)
	assert.NotNil(t, server.echo)
	assert.Equal(t, "example.com", server.config.TLSAutoDomain)
	assert.Equal(t, autocert.DirCache("/var/www/.cache"), server.echo.AutoTLSManager.Cache)
}

func TestServerGracefulShutdown(t *testing.T) {
	cnf := conf{
		HttpBindingAddress: ":8080",
		VaultPrefix:        "cubbyhole/",
		AllowedOrigins:     []string{"*"},
	}
	handlers := NewSecretHandlers(&FakeSecretMsgStorer{})
	server := NewServer(cnf, handlers)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err := server.Shutdown(ctx)
	assert.NoError(t, err)
}

func TestServerHandlersIntegration(t *testing.T) {
	cnf := conf{
		HttpBindingAddress: ":8080",
		VaultPrefix:        "cubbyhole/",
		AllowedOrigins:     []string{"*"},
	}
	// Use valid Vault token format (hvs. prefix + 24 alphanumeric chars)
	validToken := "hvs.CABAAAAAAQAAAAAAAAAABBBB"
	storage := &FakeSecretMsgStorer{
		token: validToken,
		msg:   "secret message",
	}
	handlers := NewSecretHandlers(storage)
	server := NewServer(cnf, handlers)

	// Test GET /secret with valid token
	req := httptest.NewRequest(http.MethodGet, "/secret?token="+validToken, nil)
	rec := httptest.NewRecorder()
	server.handler().ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "{\"msg\":\"secret message\"}\n", rec.Body.String())
	assert.Equal(t, "application/json", rec.Header().Get(echo.HeaderContentType))

	// Invalid token format is rejected with a JSON error body
	req = httptest.NewRequest(http.MethodGet, "/secret?token=bad", nil)
	rec = httptest.NewRecorder()
	server.handler().ServeHTTP(rec, req)

	assert.Equal(t, http.StatusBadRequest, rec.Code)
	var errBody map[string]string
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &errBody))
	assert.Len(t, errBody, 1)
	assert.NotEmpty(t, errBody["message"])
}

func TestServerRateLimiting(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping rate limit test in short mode")
	}

	cnf := conf{
		HttpBindingAddress: ":8080",
		VaultPrefix:        "cubbyhole/",
		AllowedOrigins:     []string{"*"},
	}
	handlers := NewSecretHandlers(&FakeSecretMsgStorer{})
	server := NewServer(cnf, handlers)

	// Make rapid requests to trigger rate limit
	successCount := 0
	rateLimitCount := 0

	// Enough rapid requests to exhaust the burst and outpace any refill.
	for i := 0; i < rateLimitBurst+rateLimitRate; i++ {
		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		req.Header.Set("X-Real-IP", "192.168.1.1")
		rec := httptest.NewRecorder()
		server.handler().ServeHTTP(rec, req)

		switch rec.Code {
		case http.StatusOK:
			successCount++
		case http.StatusTooManyRequests:
			if rateLimitCount == 0 {
				assert.Equal(t, "{\"error\":\"rate limit exceeded\"}\n", rec.Body.String())
			}
			rateLimitCount++
		}
	}

	// Should have some rate limited requests
	assert.Greater(t, rateLimitCount, 0, "Rate limiter should have triggered")
}

func TestServerGzipCompression(t *testing.T) {
	validToken := "hvs.CABAAAAAAQAAAAAAAAAABBBB"

	tests := []struct {
		name           string
		path           string
		acceptEncoding string
		setupStorage   func() *FakeSecretMsgStorer
		expectedStatus int
		expectGzip     bool
		checkVary      bool
	}{
		{
			name:           "health endpoint with gzip support",
			path:           "/health",
			acceptEncoding: "gzip",
			setupStorage:   func() *FakeSecretMsgStorer { return &FakeSecretMsgStorer{} },
			expectedStatus: http.StatusOK,
			expectGzip:     true,
			checkVary:      true,
		},
		{
			name:           "health endpoint without gzip support",
			path:           "/health",
			acceptEncoding: "",
			setupStorage:   func() *FakeSecretMsgStorer { return &FakeSecretMsgStorer{} },
			expectedStatus: http.StatusOK,
			expectGzip:     false,
			checkVary:      false,
		},
		{
			name:           "API JSON response with gzip support",
			path:           "/secret?token=" + validToken,
			acceptEncoding: "gzip",
			setupStorage: func() *FakeSecretMsgStorer {
				return &FakeSecretMsgStorer{
					token: validToken,
					msg:   "This is a secret message that is long enough to benefit from gzip compression",
				}
			},
			expectedStatus: http.StatusOK,
			expectGzip:     true,
			checkVary:      true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cnf := conf{
				HttpBindingAddress: ":8080",
				VaultPrefix:        "cubbyhole/",
				AllowedOrigins:     []string{"*"},
			}
			storage := tt.setupStorage()
			handlers := NewSecretHandlers(storage)
			server := NewServer(cnf, handlers)

			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			if tt.acceptEncoding != "" {
				req.Header.Set("Accept-Encoding", tt.acceptEncoding)
			}
			rec := httptest.NewRecorder()
			server.handler().ServeHTTP(rec, req)

			assert.Equal(t, tt.expectedStatus, rec.Code)

			if tt.expectGzip {
				assert.Equal(t, "gzip", rec.Header().Get("Content-Encoding"), "Response should be gzip compressed")
			} else {
				assert.Empty(t, rec.Header().Get("Content-Encoding"), "Response should not be compressed")
			}

			if tt.checkVary {
				// The gzip middleware Add()s a separate Vary value (CORS
				// adds "Origin"), so inspect all values, not Get() which
				// returns only the first.
				varyValues := rec.Header().Values("Vary")
				assert.NotEmpty(t, varyValues, "Should have Vary header")
				assert.Contains(t, varyValues, "Accept-Encoding", "Vary header should be set by the gzip middleware")
			}
		})
	}
}

// TestGzipRangeRequests verifies that Range requests are not gzip-compressed:
// compressing a 206 Partial Content response would replace the body with gzip
// data while Content-Range/Content-Length still describe the identity
// representation, corrupting any range-capable client's download.
func TestGzipRangeRequests(t *testing.T) {
	// Static handlers resolve files relative to the working directory, so run
	// the test against a temporary "static/" tree.
	tmp := t.TempDir()
	t.Chdir(tmp)
	if err := os.MkdirAll(filepath.Join(tmp, "static", "locales"), 0o755); err != nil {
		t.Fatal(err)
	}
	content := []byte(strings.Repeat("0123456789abcdef", 16)) // 256 bytes, gzip-compressible
	if err := os.WriteFile(filepath.Join(tmp, "static", "locales", "test.json"), content, 0o644); err != nil {
		t.Fatal(err)
	}

	cnf := conf{
		HttpBindingAddress: ":8080",
		VaultPrefix:        "cubbyhole/",
		AllowedOrigins:     []string{"*"},
	}
	server := NewServer(cnf, NewSecretHandlers(&FakeSecretMsgStorer{}))

	t.Run("range request is served uncompressed with correct Content-Range", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/static/locales/test.json", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		req.Header.Set("Range", "bytes=0-99")
		rec := httptest.NewRecorder()
		server.handler().ServeHTTP(rec, req)

		assert.Equal(t, http.StatusPartialContent, rec.Code)
		assert.Empty(t, rec.Header().Get("Content-Encoding"), "Range responses must not be compressed")
		assert.Equal(t, "bytes 0-99/256", rec.Header().Get("Content-Range"))
		assert.Equal(t, content[0:100], rec.Body.Bytes(), "Body must be the exact identity byte range")
	})

	t.Run("full request is served gzip-compressed", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/static/locales/test.json", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		server.handler().ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "gzip", rec.Header().Get("Content-Encoding"), "Response should be gzip compressed")

		zr, err := gzip.NewReader(rec.Body)
		require.NoError(t, err)
		decompressed, err := io.ReadAll(zr)
		require.NoError(t, err)
		assert.Equal(t, content, decompressed)
	})
}

// TestParseTrustedProxies pins the parsed NETWORKS, not just their count: a
// regression returning wrong networks with the right count would silently
// change which peers count as trusted proxies — and wrongly trusting a peer
// lets it forge X-Forwarded-For. Bare IPs must become single-host networks
// (IPv4 /32, IPv6 /128).
func TestParseTrustedProxies(t *testing.T) {
	tests := []struct {
		name     string
		raw      string
		expected []string
	}{
		{"empty", "", []string{}},
		{"whitespace only", "   ", []string{}},
		{"single bare IPv4 becomes /32", "10.0.0.1", []string{"10.0.0.1/32"}},
		{"single CIDR", "10.0.0.0/8", []string{"10.0.0.0/8"}},
		{"bare IPv6 becomes /128", "fd00::1", []string{"fd00::1/128"}},
		{"multiple entries", "10.0.0.1, 192.168.0.0/16, fd00::/8",
			[]string{"10.0.0.1/32", "192.168.0.0/16", "fd00::/8"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			networks := parseTrustedProxies(tt.raw)
			got := make([]string, 0, len(networks))
			for _, network := range networks {
				got = append(got, network.String())
			}
			assert.Equal(t, tt.expected, got)
		})
	}
}

func TestTrustedClientIP(t *testing.T) {
	proxy := parseTrustedProxies("10.0.0.0/8")
	proxyV6 := parseTrustedProxies("fd00::1")

	tests := []struct {
		name       string
		remoteAddr string
		xff        string
		trusted    []*net.IPNet
		expected   string
		expectErr  bool
	}{
		{
			name:       "no trusted proxies: header ignored, connection peer used",
			remoteAddr: "203.0.113.7:1234",
			xff:        "1.2.3.4",
			trusted:    nil,
			expected:   "203.0.113.7",
		},
		{
			name:       "untrusted peer: spoofed header ignored",
			remoteAddr: "203.0.113.7:1234",
			xff:        "1.2.3.4, 5.6.7.8",
			trusted:    proxy,
			expected:   "203.0.113.7",
		},
		{
			name:       "trusted proxy: client taken from X-Forwarded-For",
			remoteAddr: "10.0.0.1:1234",
			xff:        "203.0.113.7",
			trusted:    proxy,
			expected:   "203.0.113.7",
		},
		{
			name:       "trusted proxy: right-to-left walk skips trusted hops",
			remoteAddr: "10.0.0.1:1234",
			xff:        "203.0.113.7, 10.0.0.9",
			trusted:    proxy,
			expected:   "203.0.113.7",
		},
		{
			name:       "trusted proxy, no header: falls back to peer",
			remoteAddr: "10.0.0.1:1234",
			xff:        "",
			trusted:    proxy,
			expected:   "10.0.0.1",
		},
		{
			name:       "trusted proxy, malformed header: falls back to peer",
			remoteAddr: "10.0.0.1:1234",
			xff:        "not-an-ip",
			trusted:    proxy,
			expected:   "10.0.0.1",
		},
		{
			name:       "all entries trusted: connection peer used, not an attacker-chosen entry",
			remoteAddr: "10.0.0.1:1234",
			xff:        "10.0.0.2, 10.0.0.3",
			trusted:    proxy,
			expected:   "10.0.0.1",
		},
		{
			name:       "malformed entry after trusted hop: connection peer used, not the parsed trusted hop",
			remoteAddr: "10.0.0.1:1234",
			xff:        "garbage, 10.0.0.2",
			trusted:    proxy,
			expected:   "10.0.0.1",
		},
		{
			name:       "IPv6 trusted proxy",
			remoteAddr: "[fd00::1]:1234",
			xff:        "2001:db8::1",
			trusted:    proxyV6,
			expected:   "2001:db8::1",
		},
		{
			name:       "unparseable remote address fails closed",
			remoteAddr: "garbage",
			xff:        "1.2.3.4",
			trusted:    proxy,
			expectErr:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := trustedClientIP(tt.remoteAddr, tt.xff, tt.trusted)
			if tt.expectErr {
				assert.Error(t, err)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.expected, got)
		})
	}
}

// TestRateLimitContractFloor pins the limiter's burst floor from the
// repository's security contract (rateLimitRate RPS / rateLimitBurst
// burst per client IP): a burst strictly under the burst size must all be
// admitted. A regression shrinking the limiter below the contract starves
// the burst and fails here.
func TestRateLimitContractFloor(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping rate limit test in short mode")
	}

	cnf := conf{
		HttpBindingAddress: ":8080",
		VaultPrefix:        "cubbyhole/",
	}
	e := echo.New()
	setupMiddlewares(e, cnf)
	e.GET("/probe", func(c echo.Context) error {
		return c.String(http.StatusOK, "ok")
	})

	// A burst below the burst size: no refill needed, all admitted.
	const burstRequests = rateLimitBurst - 5
	for i := 0; i < burstRequests; i++ {
		req := httptest.NewRequest(http.MethodGet, "/probe", nil)
		req.RemoteAddr = "203.0.113.7:55555"
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusOK, rec.Code,
			"a %d-request burst must be admitted (limiter shrank below the %d RPS / burst %d contract?)",
			burstRequests, rateLimitRate, rateLimitBurst)
	}
}

// TestRateLimitSpoofedHeadersShareOneBucket pins finding #5 end to end
// through the middleware stack: with no trusted proxy configured, rotating
// X-Forwarded-For from one connection must NOT earn a fresh bucket per
// request — the shared bucket must exhaust and start answering 429. This
// drives the middleware's actual IdentifierExtractor: it would fail if
// setupMiddlewares ever reverted to ctx.RealIP().
func TestRateLimitSpoofedHeadersShareOneBucket(t *testing.T) {
	cnf := conf{
		HttpBindingAddress: ":8080",
		VaultPrefix:        "cubbyhole/",
	}
	e := echo.New()
	setupMiddlewares(e, cnf)
	e.GET("/probe", func(c echo.Context) error {
		return c.String(http.StatusOK, "ok")
	})

	// Enough rapid requests to exhaust the burst and outpace any refill:
	// from one RemoteAddr with a different spoofed header each, they must
	// hit the single shared bucket.
	saw429 := false
	for i := 0; i < rateLimitBurst+rateLimitRate; i++ {
		req := httptest.NewRequest(http.MethodGet, "/probe", nil)
		req.RemoteAddr = "203.0.113.7:55555"
		req.Header.Set(echo.HeaderXForwardedFor, fmt.Sprintf("1.2.3.%d", i))
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code == http.StatusTooManyRequests {
			saw429 = true
			break
		}
		assert.Equal(t, http.StatusOK, rec.Code, "unexpected status on request %d", i+1)
	}

	assert.True(t, saw429,
		"15 requests from one RemoteAddr with rotating X-Forwarded-For must exhaust one shared bucket (no 429 seen: each spoof got a fresh bucket)")
}

// TestRateLimitExtractorErrorFailsClosedWith429 pins the extractor-error
// path: Echo routes IdentifierExtractor errors to RateLimiterConfig's
// ErrorHandler (not DenyHandler), whose default would answer 403 with the
// raw error. An unusable client identifier must fail closed with the same
// constant 429 response as an exhausted bucket, AND the underlying error
// must be logged — a systemic client-identification failure must not become
// a silent wall of 429s with no diagnostic trace.
func TestRateLimitExtractorErrorFailsClosedWith429(t *testing.T) {
	var logBuf bytes.Buffer
	cnf := conf{
		HttpBindingAddress: ":8080",
		VaultPrefix:        "cubbyhole/",
	}
	e := echo.New()
	setupMiddlewares(e, cnf)
	// echo.New() defaults the logger to ERROR, which would suppress the
	// Warnf this test asserts on (production gets INFO via NewServer).
	e.Logger.SetLevel(gommonlog.INFO)
	e.Logger.SetOutput(&logBuf)
	e.GET("/probe", func(c echo.Context) error {
		return c.String(http.StatusOK, "ok")
	})

	req := httptest.NewRequest(http.MethodGet, "/probe", nil)
	req.RemoteAddr = "not-an-address"
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusTooManyRequests, rec.Code)
	assert.Equal(t, `{"error":"rate limit exceeded"}`+"\n", rec.Body.String(),
		"the constant 429 body must not leak the underlying error")
	assert.Contains(t, logBuf.String(), "rate-limit client identification failed",
		"the extractor error must be logged, not swallowed")
}

// TestRateLimitAppendedXFFFieldIsHonored pins the multi-field handling: a
// trusted proxy that APPENDS its entry as a second X-Forwarded-For header
// field must not be ignored — Header.Get would return only the
// attacker-controlled first field and rotate buckets per request.
func TestRateLimitAppendedXFFFieldIsHonored(t *testing.T) {
	proxy := parseTrustedProxies("10.0.0.0/8")
	cnf := conf{
		HttpBindingAddress: ":8080",
		VaultPrefix:        "cubbyhole/",
		TrustedProxies:     proxy,
	}
	e := echo.New()
	setupMiddlewares(e, cnf)
	e.GET("/probe", func(c echo.Context) error {
		return c.String(http.StatusOK, "ok")
	})

	// Enough rapid requests to exhaust the burst and outpace any refill.
	saw429 := false
	for i := 0; i < rateLimitBurst+rateLimitRate; i++ {
		req := httptest.NewRequest(http.MethodGet, "/probe", nil)
		req.RemoteAddr = "10.0.0.1:55555" // trusted proxy
		// Attacker sends the first field with a fresh address each time;
		// the proxy appends the real client as a second field.
		req.Header["X-Forwarded-For"] = []string{fmt.Sprintf("1.2.3.%d", i), "203.0.113.7"}
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code == http.StatusTooManyRequests {
			saw429 = true
			break
		}
		assert.Equal(t, http.StatusOK, rec.Code, "unexpected status on request %d", i+1)
	}

	assert.True(t, saw429,
		"appended real-client field must dominate: all requests share one bucket (fresh attacker field must not rotate buckets)")
}

// TestAccessLogRemoteIPMatchesRateLimitIdentity pins the access-log
// remote_ip derivation: it must come from the same trustedClientIP logic as
// the rate limiter, not from v.RemoteIP (echo fills that via c.RealIP(),
// which honors X-Forwarded-For unconditionally). Otherwise an attacker
// rotating the header pollutes the forensic log with arbitrary IPs that
// disagree with the rate-limit identity actually enforced.
func TestAccessLogRemoteIPMatchesRateLimitIdentity(t *testing.T) {
	tests := []struct {
		name         string
		trustedProxy string
		remoteAddr   string
		xff          string
		wantIP       string
	}{
		{
			name:       "no trusted proxy: spoofed header ignored, peer logged",
			remoteAddr: "203.0.113.7:55555",
			xff:        "1.2.3.4",
			wantIP:     "203.0.113.7",
		},
		{
			name:         "trusted proxy: XFF client logged",
			trustedProxy: "10.0.0.0/8",
			remoteAddr:   "10.0.0.1:55555",
			xff:          "203.0.113.7",
			wantIP:       "203.0.113.7",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logBuf bytes.Buffer
			cnf := conf{
				HttpBindingAddress: ":8080",
				VaultPrefix:        "cubbyhole/",
				TrustedProxies:     parseTrustedProxies(tt.trustedProxy),
			}
			e := echo.New()
			setupMiddlewares(e, cnf)
			e.Logger.SetOutput(&logBuf)
			e.GET("/probe", func(c echo.Context) error {
				return c.String(http.StatusOK, "ok")
			})

			req := httptest.NewRequest(http.MethodGet, "/probe", nil)
			req.RemoteAddr = tt.remoteAddr
			req.Header.Set(echo.HeaderXForwardedFor, tt.xff)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)

			assert.Equal(t, http.StatusOK, rec.Code)
			assert.Contains(t, logBuf.String(), `"remote_ip":"`+tt.wantIP+`"`,
				"access log remote_ip must match the rate-limit identity")
		})
	}
}

// TestHTTPSRedirectForwardedProto pins how the HTTPS redirect decides the
// request scheme: X-Forwarded-Proto is honored from private-network peers
// (in-cluster ingress) and from peers listed in TrustedProxies (e.g. a
// cloud load balancer with a public address), and ignored from any other
// peer so a client cannot skip the redirect by sending the header itself.
func TestHTTPSRedirectForwardedProto(t *testing.T) {
	tests := []struct {
		name         string
		trustedProxy string
		remoteAddr   string
		proto        string
		wantRedirect bool
	}{
		{"private peer, https forwarded", "", "10.0.0.1:55555", "https", false},
		{"private peer, http forwarded", "", "10.0.0.1:55555", "http", true},
		{"public peer, header ignored", "", "203.0.113.9:55555", "https", true},
		{"public peer listed as trusted proxy", "203.0.113.0/24", "203.0.113.9:55555", "https", false},
		{"public peer outside trusted proxies", "198.51.100.0/24", "203.0.113.9:55555", "https", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cnf := conf{
				HttpBindingAddress:   ":8080",
				VaultPrefix:          "cubbyhole/",
				HttpsRedirectEnabled: true,
				TrustedProxies:       parseTrustedProxies(tt.trustedProxy),
			}
			e := echo.New()
			setupMiddlewares(e, cnf)
			e.GET("/health", func(c echo.Context) error { return c.String(http.StatusOK, "ok") })

			req := httptest.NewRequest(http.MethodGet, "http://example.com/health", nil)
			req.RemoteAddr = tt.remoteAddr
			req.Header.Set("X-Forwarded-Proto", tt.proto)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)

			if tt.wantRedirect {
				assert.Equal(t, http.StatusMovedPermanently, rec.Code)
				assert.Equal(t, "https://example.com/health", rec.Header().Get("Location"))
			} else {
				assert.Equal(t, http.StatusOK, rec.Code)
			}
		})
	}
}

// TestStaticCacheTiers pins the per-route Cache-Control policies. Locales
// must share the short tier with HTML pages so a deploy's fresh markup never
// pairs with stale locale JSON; fonts must not be immutable because their
// filenames are not content-hashed.
func TestStaticCacheTiers(t *testing.T) {
	tmp := t.TempDir()
	t.Chdir(tmp)
	for _, dir := range []string{"locales", "fonts", "icons"} {
		if err := os.MkdirAll(filepath.Join(tmp, "static", dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{
		"static/locales/en.json",
		"static/fonts/test.ttf",
		"static/icons/test.png",
	} {
		if err := os.WriteFile(filepath.Join(tmp, file), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	cnf := conf{
		HttpBindingAddress: ":8080",
		VaultPrefix:        "cubbyhole/",
		AllowedOrigins:     []string{"*"},
	}
	server := NewServer(cnf, NewSecretHandlers(&FakeSecretMsgStorer{}))

	tests := []struct {
		name        string
		path        string
		cacheHeader string
	}{
		{"locale uses the short tier", "/static/locales/en.json", "public, max-age=300, must-revalidate"},
		{"font uses the week-long tier without immutable", "/static/fonts/test.ttf", "public, max-age=604800, must-revalidate"},
		{"icon uses the 24h tier", "/static/icons/test.png", "public, max-age=86400, must-revalidate"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			rec := httptest.NewRecorder()
			server.handler().ServeHTTP(rec, req)

			require.Equal(t, http.StatusOK, rec.Code)
			assert.Equal(t, tt.cacheHeader, rec.Header().Get("Cache-Control"))
			assert.NotContains(t, rec.Header().Get("Cache-Control"), "immutable")
		})
	}

	t.Run("missing file returns 404 without cache headers", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/static/locales/missing.json", nil)
		rec := httptest.NewRecorder()
		server.handler().ServeHTTP(rec, req)

		assert.Equal(t, http.StatusNotFound, rec.Code)
		assert.Empty(t, rec.Header().Get("Cache-Control"), "Error responses must not carry cache headers")
	})
}

// accessLogLine decodes the single access-log line in buf.
func accessLogLine(t *testing.T, buf *bytes.Buffer) (string, map[string]any) {
	t.Helper()
	line := buf.String()
	require.True(t, strings.HasSuffix(line, "\n"), "log line must end with a newline")
	require.Equal(t, 1, strings.Count(line, "\n"), "expected exactly one log line")
	var entry map[string]any
	require.NoError(t, json.Unmarshal([]byte(line), &entry))
	return line, entry
}

func TestServerAccessLog(t *testing.T) {
	cnf := conf{
		HttpBindingAddress: ":8080",
		VaultPrefix:        "cubbyhole/",
		AllowedOrigins:     []string{"*"},
	}
	server := NewServer(cnf, NewSecretHandlers(&FakeSecretMsgStorer{msg: "msg"}))
	var buf bytes.Buffer
	server.echo.Logger.SetOutput(&buf)

	t.Run("request is logged as one JSON line", func(t *testing.T) {
		buf.Reset()
		req := httptest.NewRequest(http.MethodGet, "/secret?token=hvs.CABAAAAAAQAAAAAAAAAABBBB", nil)
		req.Header.Set("User-Agent", "e2e-agent")
		rec := httptest.NewRecorder()
		server.handler().ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code)

		_, entry := accessLogLine(t, &buf)
		keys := make([]string, 0, len(entry))
		for k := range entry {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		want := []string{"time", "id", "remote_ip", "host", "method", "uri", "user_agent",
			"status", "error", "latency", "latency_human", "bytes_in", "bytes_out"}
		slices.Sort(want)
		assert.Equal(t, want, keys)
		assert.Equal(t, "GET", entry["method"])
		assert.Equal(t, float64(200), entry["status"])
		assert.Equal(t, "e2e-agent", entry["user_agent"])
		assert.Equal(t, "", entry["error"])
		assert.True(t, strings.HasPrefix(entry["uri"].(string), "/secret?"))
	})

	t.Run("health is not logged", func(t *testing.T) {
		buf.Reset()
		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		rec := httptest.NewRecorder()
		server.handler().ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, 0, buf.Len())
	})

	t.Run("handler error is logged", func(t *testing.T) {
		buf.Reset()
		req := httptest.NewRequest(http.MethodGet, "/secret?token=bad", nil)
		rec := httptest.NewRecorder()
		server.handler().ServeHTTP(rec, req)
		require.Equal(t, http.StatusBadRequest, rec.Code)

		_, entry := accessLogLine(t, &buf)
		assert.Equal(t, float64(400), entry["status"])
		assert.NotEmpty(t, entry["error"])
	})
}

func TestSecretResponsePrivacy(t *testing.T) {
	const token = "hvs.CABAAAAAAQAAAAAAAAAATEST"
	cases := []struct {
		name          string
		method        string
		path          string
		body          string
		contentLength int64
		invalidPeer   bool
		store         FakeSecretMsgStorer
		want          int
	}{
		{name: "create", method: http.MethodPost, path: "/secret", body: "msg=message", store: FakeSecretMsgStorer{token: token}, want: http.StatusOK},
		{name: "invalid creation", method: http.MethodPost, path: "/secret", want: http.StatusBadRequest},
		{name: "storage error", method: http.MethodPost, path: "/secret", body: "msg=message", store: FakeSecretMsgStorer{failOnCall: 1, failErr: fmt.Errorf("storage failure")}, want: http.StatusInternalServerError},
		{name: "body limit", method: http.MethodPost, path: "/secret", contentLength: 50*1024*1024 + 1, want: http.StatusRequestEntityTooLarge},
		{name: "request denied", method: http.MethodGet, path: "/secret?token=" + token, invalidPeer: true, want: http.StatusTooManyRequests},
		{name: "retrieve", method: http.MethodGet, path: "/secret?token=" + token, store: FakeSecretMsgStorer{msg: "message"}, want: http.StatusOK},
		{name: "invalid token", method: http.MethodGet, path: "/secret?token=bad", want: http.StatusBadRequest},
		{name: "unavailable secret", method: http.MethodGet, path: "/secret?token=" + token, store: FakeSecretMsgStorer{err: fmt.Errorf("unavailable")}, want: http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := NewServer(conf{}, NewSecretHandlers(&tc.store))
			server.echo.Logger.SetOutput(io.Discard)
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			if tc.method == http.MethodPost {
				req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
			}
			if tc.contentLength > 0 {
				req.ContentLength = tc.contentLength
			}
			if tc.invalidPeer {
				req.RemoteAddr = "invalid"
			}
			rec := httptest.NewRecorder()
			server.handler().ServeHTTP(rec, req)
			assert.Equal(t, tc.want, rec.Code)
			assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
		})
	}
}

func TestLinkPagesReferrerPolicy(t *testing.T) {
	t.Chdir("../web")
	server := NewServer(conf{}, NewSecretHandlers(&FakeSecretMsgStorer{}))
	server.echo.Logger.SetOutput(io.Discard)
	for _, tc := range []struct {
		path, cache string
		status      int
	}{
		{"/?lang=fr", "", http.StatusPermanentRedirect},
		{"/msg?lang=fr", shortCacheControl, http.StatusOK},
		{"/getmsg?token=sample", "no-store, private", http.StatusOK},
		{"/getmsg?lang=fr", shortCacheControl, http.StatusOK},
	} {
		t.Run(tc.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			rec := httptest.NewRecorder()
			server.handler().ServeHTTP(rec, req)
			assert.Equal(t, tc.status, rec.Code)
			assert.Equal(t, "no-referrer", rec.Header().Get("Referrer-Policy"))
			assert.Equal(t, tc.cache, rec.Header().Get("Cache-Control"))
			assert.Contains(t, rec.Header().Get("Content-Security-Policy"), "default-src 'self'")
		})
	}
}

func TestFragmentLinkConfigResponse(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		server := NewServer(conf{MaxFileBytes: 786432, FragmentLinks: enabled}, NewSecretHandlers(&FakeSecretMsgStorer{}))
		server.echo.Logger.SetOutput(io.Discard)
		recorder := httptest.NewRecorder()
		server.handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/config", nil))
		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Equal(t, "no-store", recorder.Header().Get(echo.HeaderCacheControl))
		assert.JSONEq(t, fmt.Sprintf(`{"maxFileBytes":786432,"fragmentLinks":%t}`, enabled), recorder.Body.String())
	}
}
