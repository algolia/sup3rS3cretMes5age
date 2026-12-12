package internal

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const redactTestToken = "hvs.CABAAAAAAQAAAAAAAAAATEST"

func TestRedeemRequestValidation(t *testing.T) {
	var log bytes.Buffer
	server := NewServer(conf{}, NewSecretHandlers(&FakeSecretMsgStorer{msg: "message"}))
	server.echo.Logger.SetOutput(&log)
	for _, tc := range []struct {
		name, contentType, body string
		status                  int
	}{
		{"missing content type", "", `{"token":"` + redactTestToken + `"}`, http.StatusUnsupportedMediaType},
		{"wrong content type", echo.MIMEApplicationForm, "token=" + redactTestToken, http.StatusUnsupportedMediaType},
		{"empty", echo.MIMEApplicationJSON, ``, http.StatusBadRequest},
		{"malformed", echo.MIMEApplicationJSON, `{"token":"` + redactTestToken, http.StatusBadRequest},
		{"unknown member", echo.MIMEApplicationJSON, `{"token":"` + redactTestToken + `","unused":"private-body-value"}`, http.StatusBadRequest},
		{"duplicate member", echo.MIMEApplicationJSON, `{"token":"` + redactTestToken + `","token":"` + redactTestToken + `"}`, http.StatusBadRequest},
		{"case mismatch", echo.MIMEApplicationJSON, `{"Token":"` + redactTestToken + `"}`, http.StatusBadRequest},
		{"missing token", echo.MIMEApplicationJSON, `{}`, http.StatusBadRequest},
		{"wrong token type", echo.MIMEApplicationJSON, `{"token":12}`, http.StatusBadRequest},
		{"null token", echo.MIMEApplicationJSON, `{"token":null}`, http.StatusBadRequest},
		{"array", echo.MIMEApplicationJSON, `[]`, http.StatusBadRequest},
		{"trailing input", echo.MIMEApplicationJSON, `{"token":"` + redactTestToken + `"}{}`, http.StatusBadRequest},
		{"oversized", echo.MIMEApplicationJSON, strings.Repeat(" ", 4097), http.StatusRequestEntityTooLarge},
		{"valid JSON with parameters", "application/json; charset=utf-8", `{"token":"` + redactTestToken + `"}`, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// A query token cannot substitute for any missing or malformed body.
			req := httptest.NewRequest(http.MethodPost, "/secret/redeem?token="+redactTestToken, strings.NewReader(tc.body))
			req.Header.Set(echo.HeaderContentType, tc.contentType)
			rec := httptest.NewRecorder()
			server.handler().ServeHTTP(rec, req)
			assert.Equal(t, tc.status, rec.Code)
			assert.Equal(t, "no-store", rec.Header().Get(echo.HeaderCacheControl))
			assert.NotContains(t, rec.Body.String(), redactTestToken)
			assert.NotContains(t, rec.Body.String(), "private-body-value")
		})
	}
	assert.Contains(t, log.String(), "token=REDACTED")
	assert.NotContains(t, log.String(), redactTestToken)
	assert.NotContains(t, log.String(), "private-body-value")
}

func TestRedeemMatchesGetResponse(t *testing.T) {
	for _, tc := range []struct {
		name, token, message, wantBody string
		storeError                     error
		status                         int
	}{
		{"message", redactTestToken, "<example>\n秘密", "{\"msg\":\"\\u003cexample\\u003e\\n秘密\"}\n", nil, http.StatusOK},
		{"invalid", "private-invalid-value", "", "{\"message\":\"invalid token format\"}\n", nil, http.StatusBadRequest},
		{"unavailable", redactTestToken, "", "{\"message\":\"secret not found or already consumed\"}\n", fmt.Errorf("Vault error for %s", redactTestToken), http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var log bytes.Buffer
			server := NewServer(conf{}, NewSecretHandlers(&FakeSecretMsgStorer{msg: tc.message, err: tc.storeError}))
			server.echo.Logger.SetOutput(&log)
			for _, req := range []*http.Request{
				httptest.NewRequest(http.MethodGet, "/secret?token="+url.QueryEscape(tc.token), nil),
				newRedeemRequest(t, "/secret/redeem", tc.token),
			} {
				rec := httptest.NewRecorder()
				server.handler().ServeHTTP(rec, req)
				assert.Equal(t, tc.status, rec.Code)
				assert.Equal(t, tc.wantBody, rec.Body.String())
				assert.Equal(t, echo.MIMEApplicationJSON, rec.Header().Get(echo.HeaderContentType))
				assert.Equal(t, "no-store", rec.Header().Get(echo.HeaderCacheControl))
			}
			assert.NotContains(t, log.String(), tc.token)
			if tc.storeError != nil {
				assert.Contains(t, log.String(), "Vault error for REDACTED")
			}
		})
	}
}

func TestConcurrentGetAndRedeem(t *testing.T) {
	listener, client := createTestVault(t)
	t.Cleanup(func() { _ = listener.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	store, err := NewVault(ctx, client.Address(), "cubbyhole/", client.Token())
	require.NoError(t, err)
	server := NewServer(conf{}, NewSecretHandlers(store))
	server.echo.Logger.SetOutput(io.Discard)
	app := httptest.NewServer(server.handler())
	t.Cleanup(app.Close)

	const msg = "concurrent redemption"
	token, err := store.Store(msg, "")
	require.NoError(t, err)
	get, err := http.NewRequest(http.MethodGet, app.URL+"/secret?token="+url.QueryEscape(token), nil)
	require.NoError(t, err)
	post := newRedeemRequest(t, app.URL+"/secret/redeem", token)
	start := make(chan struct{})
	type result struct {
		body   []byte
		status int
		err    error
	}
	results := make(chan result, 2)
	for _, req := range []*http.Request{get, post} {
		go func() {
			<-start
			res, err := app.Client().Do(req)
			if err != nil {
				results <- result{err: err}
				return
			}
			defer func() { _ = res.Body.Close() }()
			body, err := io.ReadAll(res.Body)
			results <- result{body: body, status: res.StatusCode, err: err}
		}()
	}
	close(start)
	statuses := make([]int, 0, 2)
	for range 2 {
		r := <-results
		require.NoError(t, r.err)
		statuses = append(statuses, r.status)
		if r.status == http.StatusOK {
			assert.Equal(t, "{\"msg\":\""+msg+"\"}\n", string(r.body))
		} else {
			assert.Equal(t, "{\"message\":\"secret not found or already consumed\"}\n", string(r.body))
		}
	}
	assert.ElementsMatch(t, []int{http.StatusOK, http.StatusNotFound}, statuses)
}

func newRedeemRequest(t *testing.T, path, token string) *http.Request {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, path, strings.NewReader(fmt.Sprintf(`{"token":%q}`, token)))
	require.NoError(t, err)
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	// Supply the usual listener peer when using the request with a recorder.
	req.RemoteAddr = "192.0.2.1:1234"
	return req
}
