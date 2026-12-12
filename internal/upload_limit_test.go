package internal

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	vaulthttp "github.com/hashicorp/vault/http"
	"github.com/hashicorp/vault/internalshared/configutil"
	hashivault "github.com/hashicorp/vault/vault"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func multipartSecret(t *testing.T, message, filename string, content []byte) (*bytes.Buffer, string) {
	t.Helper()
	body := new(bytes.Buffer)
	form := multipart.NewWriter(body)
	require.NoError(t, form.WriteField("msg", message))
	file, err := form.CreateFormFile("file", filename)
	require.NoError(t, err)
	_, err = file.Write(content)
	require.NoError(t, err)
	require.NoError(t, form.Close())
	return body, form.FormDataContentType()
}

func TestAttachmentLimitRejectsBeforeStorage(t *testing.T) {
	store := &FakeSecretMsgStorer{}
	server := NewServer(conf{MaxFileBytes: 3}, NewSecretHandlers(store))
	body, contentType := multipartSecret(t, "message", "file.txt", []byte("1234"))
	req := httptest.NewRequest(http.MethodPost, "/secret", body)
	req.Header.Set("Content-Type", contentType)
	rec := httptest.NewRecorder()
	server.handler().ServeHTTP(rec, req)
	assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
	assert.JSONEq(t, `{"message":"file too large"}`, rec.Body.String())
	assert.Zero(t, store.storeCalls)
}

func TestAttachmentLimitOverHTTP(t *testing.T) {
	core, _, token := hashivault.TestCoreUnsealed(t)
	defaultListener, defaultAddress := vaulthttp.TestServer(t, core)
	t.Cleanup(func() { _ = defaultListener.Close() })
	largeListener, largeAddress := vaulthttp.TestListener(t)
	vaulthttp.TestServerWithListenerAndProperties(t, largeListener, largeAddress, core, &hashivault.HandlerProperties{
		Core: core,
		ListenerConfig: &configutil.Listener{
			CustomMaxJSONStringValueLength: 2 * 1024 * 1024,
		},
	})
	t.Cleanup(func() { _ = largeListener.Close() })

	const devLimit = 786432
	const customLimit = 800 * 1024
	for _, tc := range []struct {
		name    string
		address string
		limit   int64
		size    int
		status  int
	}{
		{"below dev limit", defaultAddress, devLimit, devLimit - 1, http.StatusOK},
		{"at dev limit", defaultAddress, devLimit, devLimit, http.StatusOK},
		{"above dev limit", defaultAddress, devLimit, devLimit + 1, http.StatusRequestEntityTooLarge},
		{"larger configured limit", largeAddress, customLimit, customLimit, http.StatusOK},
		{"disabled limit", largeAddress, 0, customLimit, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)
			store, err := NewVault(ctx, tc.address, "cubbyhole/", token)
			require.NoError(t, err)
			server := NewServer(conf{MaxFileBytes: tc.limit}, NewSecretHandlers(store))
			server.echo.Logger.SetOutput(io.Discard)
			listener := httptest.NewServer(server.handler())
			t.Cleanup(listener.Close)

			configResponse, err := listener.Client().Get(listener.URL + "/config")
			require.NoError(t, err)
			defer func() { _ = configResponse.Body.Close() }()
			require.Equal(t, http.StatusOK, configResponse.StatusCode)
			assert.Equal(t, "no-store", configResponse.Header.Get("Cache-Control"))
			var config struct {
				MaxFileBytes int64 `json:"maxFileBytes"`
			}
			require.NoError(t, json.UnmarshalRead(configResponse.Body, &config))
			assert.Equal(t, tc.limit, config.MaxFileBytes)

			const msg, filename = "message", "file.bin"
			content := bytes.Repeat([]byte{0xa5}, tc.size)
			body, contentType := multipartSecret(t, msg, filename, content)
			res, err := listener.Client().Post(listener.URL+"/secret", contentType, body)
			require.NoError(t, err)
			defer func() { _ = res.Body.Close() }()
			require.Equal(t, tc.status, res.StatusCode)
			if tc.status == http.StatusRequestEntityTooLarge {
				var response map[string]string
				require.NoError(t, json.UnmarshalRead(res.Body, &response))
				assert.Equal(t, map[string]string{"message": "file too large"}, response)
				return
			}

			var tokens TokenResponse
			require.NoError(t, json.UnmarshalRead(res.Body, &tokens))
			require.NotEmpty(t, tokens.Token)
			require.NotEmpty(t, tokens.FileToken)
			assert.Equal(t, filename, tokens.FileName)
			for _, part := range []struct{ token, want string }{
				{tokens.Token, msg},
				{tokens.FileToken, base64.StdEncoding.EncodeToString(content)},
			} {
				res, err := listener.Client().Get(listener.URL + "/secret?token=" + url.QueryEscape(part.token))
				require.NoError(t, err)
				defer func() { _ = res.Body.Close() }()
				require.Equal(t, http.StatusOK, res.StatusCode)
				var secret MsgResponse
				require.NoError(t, json.UnmarshalRead(res.Body, &secret))
				assert.True(t, part.want == secret.Msg, "retrieved content differs")
			}
		})
	}
}
