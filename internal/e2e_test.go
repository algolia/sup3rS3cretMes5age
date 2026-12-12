package internal

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestE2E drives the real HTTP stack (middleware, routing, serializer) against
// an in-process Vault. Requests stay under the rate limiter's burst of 20.
func TestE2E(t *testing.T) {
	ln, c := createTestVault(t)
	defer func() { _ = ln.Close() }()

	const prefix = "cubbyhole/"
	v, err := NewVault(t.Context(), c.Address(), prefix, c.Token())
	require.NoError(t, err)
	srv := httptest.NewServer(NewServer(conf{VaultPrefix: prefix, AllowedOrigins: []string{"*"}}, NewSecretHandlers(v)).handler())
	defer srv.Close()
	client := srv.Client()

	post := func(t *testing.T, fields map[string]string, fileName string, fileContent []byte) *http.Response {
		t.Helper()
		body := &bytes.Buffer{}
		w := multipart.NewWriter(body)
		for k, val := range fields {
			require.NoError(t, w.WriteField(k, val))
		}
		if fileName != "" {
			part, err := w.CreateFormFile("file", fileName)
			require.NoError(t, err)
			_, err = part.Write(fileContent)
			require.NoError(t, err)
		}
		require.NoError(t, w.Close())
		resp, err := client.Post(srv.URL+"/secret", w.FormDataContentType(), body)
		require.NoError(t, err)
		t.Cleanup(func() { _ = resp.Body.Close() })
		return resp
	}
	get := func(t *testing.T, path string) (*http.Response, []byte) {
		t.Helper()
		resp, err := client.Get(srv.URL + path)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()
		b, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return resp, b
	}
	secretPath := func(token string) string { return "/secret?token=" + url.QueryEscape(token) }

	readOnce := func(t *testing.T, token, want string) {
		t.Helper()
		resp, body := get(t, secretPath(token))
		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "no-store", resp.Header.Get("Cache-Control"))
		assert.Equal(t, want, string(body))
		resp, body = get(t, secretPath(token))
		assert.Equal(t, http.StatusNotFound, resp.StatusCode)
		assert.Equal(t, "{\"message\":\"secret not found or already consumed\"}\n", string(body))
	}

	for _, tt := range []struct {
		name, ttl, filename string
		file                []byte
	}{
		{name: "CLI stdin"},
		{name: "empty file", ttl: "1m", filename: "empty.txt"},
		{name: "attachment", ttl: "168h", filename: "sample.txt", file: []byte{0, 1, 255}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// curl -F 'msg=<-' sends stdin as a plain multipart field.
			fields := map[string]string{"msg": "e2e <secret> & ✓\n"}
			if tt.ttl != "" {
				fields["ttl"] = tt.ttl
			}
			resp := post(t, fields, tt.filename, tt.file)
			require.Equal(t, http.StatusOK, resp.StatusCode)
			assert.Equal(t, "application/json", resp.Header.Get("Content-Type"))
			var result map[string]string
			require.NoError(t, json.NewDecoder(resp.Body).Decode(&result))
			require.True(t, tokenRegex.MatchString(result["token"]))
			if len(tt.file) == 0 {
				require.Len(t, result, 1)
			} else {
				require.Len(t, result, 3)
				require.True(t, tokenRegex.MatchString(result["filetoken"]))
				require.True(t, result["token"] != result["filetoken"])
				assert.Equal(t, tt.filename, result["filename"])
				readOnce(t, result["filetoken"], "{\"msg\":\""+base64.StdEncoding.EncodeToString(tt.file)+"\"}\n")
			}
			readOnce(t, result["token"], "{\"msg\":\"e2e \\u003csecret\\u003e \\u0026 ✓\\n\"}\n")
		})
	}
	for _, ttl := range []string{"59s", "169h"} {
		t.Run(ttl, func(t *testing.T) {
			resp := post(t, map[string]string{"msg": "sample", "ttl": ttl}, "", nil)
			assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
		})
	}
	t.Run("invalid token", func(t *testing.T) {
		resp, _ := get(t, "/secret?token=not-a-token")
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	})
	t.Run("health", func(t *testing.T) {
		resp, body := get(t, "/health")
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "OK", string(body))
	})
}
