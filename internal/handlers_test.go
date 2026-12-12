package internal

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMain points the supported-language list at the real locales directory
// so tests run against the same source of truth as production startup.
func TestMain(m *testing.M) {
	langs, err := loadSupportedLanguages("../web/static/locales")
	if err != nil {
		fmt.Fprintf(os.Stderr, "test setup: %v\n", err)
		os.Exit(1)
	}
	supportedLanguages = langs
	os.Exit(m.Run())
}

// TestLocalesManifestMatchesDirectory fails when a locale file is added or
// removed without regenerating web/static/locales-manifest.json, which the
// client uses as its language list.
func TestLocalesManifestMatchesDirectory(t *testing.T) {
	langs, err := loadSupportedLanguages("../web/static/locales")
	require.NoError(t, err)

	data, err := os.ReadFile("../web/static/locales-manifest.json")
	require.NoError(t, err)

	var manifest struct {
		Languages []string `json:"languages"`
	}
	require.NoError(t, json.Unmarshal(data, &manifest))
	assert.Equal(t, langs, manifest.Languages)
}

// TestLocalesHaveSameKeysAsEnglish fails when a locale file misses or adds a
// key relative to en.json. A missing key would otherwise degrade silently:
// the client falls back to the shipped English text for it.
func TestLocalesHaveSameKeysAsEnglish(t *testing.T) {
	const dir = "../web/static/locales"

	readKeys := func(name string) []string {
		data, err := os.ReadFile(filepath.Join(dir, name))
		require.NoError(t, err, name)
		var m map[string]string
		require.NoError(t, json.Unmarshal(data, &m), name)
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		return keys
	}

	want := readKeys("en.json")
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	require.NoError(t, err)
	require.NotEmpty(t, files)
	for _, f := range files {
		name := filepath.Base(f)
		assert.Equal(t, want, readKeys(name), "%s must have exactly the keys of en.json", name)
	}
}

type FakeSecretMsgStorer struct {
	msg           string
	token         string
	err           error
	lastUsedToken string
	lastMsg       string
	// failOnCall/failErr make the Nth Store call fail, to simulate
	// distinct failures for the file upload and the message itself.
	storeCalls int
	failOnCall int
	failErr    error
}

func (f *FakeSecretMsgStorer) Get(token string) (msg string, err error) {
	f.lastUsedToken = token
	return f.msg, f.err
}

func (f *FakeSecretMsgStorer) Store(msg string, ttl string) (token string, err error) {
	f.lastMsg = msg
	f.storeCalls++
	if f.failOnCall > 0 && f.storeCalls == f.failOnCall {
		return "", f.failErr
	}
	return f.token, f.err
}

func TestPrimaryLanguageTag(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"fr", "fr"},
		{"fr-CA", "fr"},
		{"fr_CA", "fr"},
		{"DE", "de"},
		{"  it  ", "it"},
		{"*", ""},
		{"", ""},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.expected, primaryLanguageTag(tt.input), "primaryLanguageTag(%q)", tt.input)
	}
}

func TestParseAcceptLanguage(t *testing.T) {
	tests := []struct {
		name     string
		header   string
		expected string
	}{
		{"simple preference", "de", "de"},
		{"q-values respected", "de;q=0.9,fr;q=0.8", "de"},
		{"higher q wins regardless of order", "fr;q=0.1,en;q=0.9", "en"},
		{"bare tag outranks weighted tag", "fr;q=0.5,en", "en"},
		{"region subtag stripped", "fr-CA,de", "fr"},
		{"case insensitive", "FR,DE", "fr"},
		{"unsupported languages ignored", "pt-BR,ja;q=0.9,es;q=0.5", "es"},
		{"wildcard entries skipped", "*,es;q=0.5", "es"},
		{"unsupported only yields empty", "pt-BR,ja", ""},
		{"empty header yields empty", "", ""},
		{"malformed q ignored, default 1.0 used", "de;q=abc,fr;q=0.2", "de"},
		{"uppercase Q parsed (param names case-insensitive)", "en;Q=0,fr;q=0.5", "fr"},
		{"out-of-range q ignored, default 1.0 used", "de;q=5,fr;q=0.5", "de"},
		{"negative q ignored, default 1.0 used", "de;q=-1,fr;q=0.5", "de"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, parseAcceptLanguage(tt.header))
		})
	}
}

func TestResolveLanguage(t *testing.T) {
	tests := []struct {
		name      string
		langParam string
		header    string
		expected  string
	}{
		{"lang param wins", "de", "fr", "de"},
		{"region param normalized", "fr-CA", "de", "fr"},
		{"invalid param falls through to header", "pt", "fr", "fr"},
		{"no param uses header", "", "fr-CA", "fr"},
		{"q-values parsed from header", "", "de;q=0.9,fr;q=0.8", "de"},
		{"wildcard falls to default", "", "*", "en"},
		{"nothing set defaults to en", "", "", "en"},
		{"uppercase param lowercased", "FR", "", "fr"},
		{"uppercase header lowercased", "", "DE", "de"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, resolveLanguage(tt.langParam, tt.header))
		})
	}
}

func TestInitSupportedLanguagesRequiresEnglishFallback(t *testing.T) {
	tmp := t.TempDir()
	// Non-English locales alone are not enough: 'en' is the hardcoded
	// fallback in resolveLanguage and the client, so startup must refuse.
	if err := os.WriteFile(filepath.Join(tmp, "fr.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := InitSupportedLanguages(tmp)
	assert.ErrorContains(t, err, "en.json")

	if err := os.WriteFile(filepath.Join(tmp, "en.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	assert.NoError(t, InitSupportedLanguages(tmp))
}

func TestHTMLCachePolicies(t *testing.T) {
	t.Run("publicHTMLCache uses the shared short tier", func(t *testing.T) {
		e := echo.New()
		req := httptest.NewRequest(http.MethodGet, "/msg", nil)
		assert.Equal(t, shortCacheControl, publicHTMLCache(e.NewContext(req, nil)))
	})

	t.Run("getmsgHTMLCache disables storage for token-bearing URLs", func(t *testing.T) {
		e := echo.New()
		req := httptest.NewRequest(http.MethodGet, "/getmsg?token=hvs.CABAAAAAAQAAAAAAAAAABBBB", nil)
		assert.Equal(t, "no-store, private", getmsgHTMLCache(e.NewContext(req, nil)))
	})

	t.Run("getmsgHTMLCache uses the shared short tier without token", func(t *testing.T) {
		e := echo.New()
		req := httptest.NewRequest(http.MethodGet, "/getmsg", nil)
		assert.Equal(t, shortCacheControl, getmsgHTMLCache(e.NewContext(req, nil)))
	})
}

func TestHTMLLocalePreloads(t *testing.T) {
	t.Chdir("../web")
	previousLanguages := supportedLanguages
	t.Cleanup(func() { supportedLanguages = previousLanguages })
	require.NoError(t, InitSupportedLanguages("static/locales"))
	server := NewServer(conf{}, NewSecretHandlers(&FakeSecretMsgStorer{}))
	for _, tt := range []struct {
		path           string
		acceptLanguage string
		language       string
	}{
		{"/msg?lang=DE-de", "fr", "de"},
		{"/getmsg?lang=unknown", "de;q=0.4, ar;q=0.9", "ar"},
		{"/msg", "unknown", "en"},
		{"/health", "ar", ""},
		{"/static/locales/en.json", "ar", ""},
	} {
		t.Run(tt.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			req.Header.Set("Accept-Language", tt.acceptLanguage)
			rec := httptest.NewRecorder()
			server.handler().ServeHTTP(rec, req)

			require.Equal(t, http.StatusOK, rec.Code)
			if tt.language == "" {
				assert.Empty(t, rec.Header().Values("Link"))
				return
			}
			assert.Equal(t, tt.language, rec.Header().Get("Content-Language"))
			assert.Contains(t, rec.Header().Get("Vary"), "Accept-Language")
			assert.Equal(t, []string{
				"</static/locales-manifest.json>; rel=preload; as=fetch; crossorigin=anonymous",
				"</static/locales/" + tt.language + ".json>; rel=preload; as=fetch; crossorigin=anonymous",
			}, rec.Header().Values("Link"))
		})
	}
}

func TestGetMsgHandler(t *testing.T) {
	tests := []struct {
		name           string
		token          string
		storedMsg      string
		storeErr       error
		expectedStatus int
		expectedMsg    string
		expectError    bool
	}{
		{
			name:           "successful message retrieval",
			token:          "hvs.CABAAAAAAQAAAAAAAAAABBBB",
			storedMsg:      "secret",
			storeErr:       nil,
			expectedStatus: http.StatusOK,
			expectedMsg:    "{\"msg\":\"secret\"}\n",
			expectError:    false,
		},
		{
			name:           "message retrieval with error",
			token:          "hvs.CABAAAAAAQAAAAAAAAAABBBB",
			storedMsg:      "secret",
			storeErr:       errors.New("expired"),
			expectedStatus: http.StatusNotFound,
			expectedMsg:    "",
			expectError:    true,
		},
		{
			name:           "invalid token format",
			token:          "invalid-token-123",
			storedMsg:      "",
			storeErr:       nil,
			expectedStatus: http.StatusBadRequest,
			expectedMsg:    "",
			expectError:    true,
		},
		// The rejected token must never be reflected: the response body is
		// constant, and echoing the token would leak it to the client and
		// into the access log via the logger's error field.
		{
			name:           "rejected token is not echoed in the response",
			token:          "hvs.REJECTEDTOKEN0000000000000",
			storedMsg:      "",
			storeErr:       nil,
			expectedStatus: http.StatusBadRequest,
			expectedMsg:    "",
			expectError:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := echo.New()
			req := httptest.NewRequest(http.MethodGet, "/?token="+tt.token, nil)
			rec := httptest.NewRecorder()
			c := e.NewContext(req, rec)

			s := &FakeSecretMsgStorer{msg: tt.storedMsg, err: tt.storeErr}
			h := NewSecretHandlers(s)
			err := h.GetMsgHandler(c)

			if tt.expectError {
				var he *echo.HTTPError
				require.ErrorAs(t, err, &he)
				assert.Equal(t, tt.expectedStatus, he.Code)
				if tt.expectedStatus == http.StatusBadRequest {
					// Token validation must run before any Vault lookup (path-injection guard).
					assert.Empty(t, s.lastUsedToken)
					// Token-validation rejections must be constant and
					// must never carry the rejected token.
					assert.Equal(t, "invalid token format", he.Message)
					assert.NotContains(t, fmt.Sprint(he.Message), tt.token)
				}
			} else {
				require.NoError(t, err)
				assert.Equal(t, tt.token, s.lastUsedToken)
				assert.Equal(t, tt.expectedStatus, rec.Code)
				assert.Equal(t, tt.expectedMsg, rec.Body.String())
				// One-time secret responses must never be cacheable: a
				// cached copy would let a second reader get the message.
				assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
			}
		})
	}
}

func TestHealthHandler(t *testing.T) {
	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	err := healthHandler(c)

	assert.NoError(t, err)
	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestRedirectHandler(t *testing.T) {
	tests := []struct {
		name             string
		url              string
		expectedLocation string
	}{
		{"root without query", "/", "/msg"},
		{"query string preserved", "/?lang=fr", "/msg?lang=fr"},
		{"multiple params preserved", "/?lang=fr&x=1", "/msg?lang=fr&x=1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := echo.New()
			req := httptest.NewRequest(http.MethodGet, tt.url, nil)
			rec := httptest.NewRecorder()
			c := e.NewContext(req, rec)

			err := redirectHandler(c)
			assert.NoError(t, err)

			assert.Equal(t, http.StatusPermanentRedirect, rec.Code)
			assert.Equal(t, tt.expectedLocation, rec.Result().Header.Get("Location"))
		})
	}
}

func TestIsValidTTL(t *testing.T) {
	tests := []struct {
		ttl   string
		valid bool
	}{
		{"1h", true},
		{"30m", true},
		{"2h30m", true},
		{"48h", true},
		{"168h", true},      // 7 days - maximum
		{"169h", false},     // exceeds maximum
		{"30s", false},      // below minimum
		{"0h", false},       // zero duration
		{"", false},         // empty
		{"invalid", false},  // invalid format
		{"1d", false},       // 'd' not supported by Go
		{"-1h", false},      // negative duration
		{"1m", true},        // minimum
		{"59s", false},      // just below minimum
		{"168h0m1s", false}, // just above maximum
	}

	for _, tt := range tests {
		t.Run(tt.ttl, func(t *testing.T) {
			assert.Equal(t, tt.valid, isValidTTL(tt.ttl))
		})
	}
}

func TestValidateVaultToken(t *testing.T) {
	tests := []struct {
		name  string
		token string
		valid bool
	}{
		{"hvs 24 chars", "hvs." + strings.Repeat("A", 24), true},
		{"hvb 24 chars", "hvb." + strings.Repeat("a", 24), true},
		{"legacy 93 chars", "hvs." + strings.Repeat("a_-", 31), true},
		{"empty", "", false},
		{"legacy s. prefix", "s." + strings.Repeat("A", 24), false},
		{"hvs 23 chars", "hvs." + strings.Repeat("A", 23), false},
		{"hvs 25 chars", "hvs." + strings.Repeat("A", 25), false},
		{"path traversal", "hvs." + strings.Repeat("A", 22) + "/..", false},
		{"legacy one short", "hvs." + strings.Repeat("a", 90), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateVaultToken(tt.token)
			if tt.valid {
				assert.NoError(t, err)
			} else {
				assert.Error(t, err)
			}
		})
	}
}

func TestValidateMsg(t *testing.T) {
	tests := []struct {
		name    string
		msg     string
		wantErr bool
	}{
		{"valid message", "test secret", false},
		{"empty message", "", true},
		{"message too large", strings.Repeat("a", 1024*1024+1), true},
		{"message at limit", strings.Repeat("a", 1024*1024), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateMsg(tt.msg)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestCreateMsgHandler(t *testing.T) {
	tests := []struct {
		name       string
		msg        string
		ttl        string
		errMessage string
	}{
		{"valid message and ttl", "hello world", "1h", ""},
		{"valid message, no ttl", "hello world", "", ""},
		{"empty message", "", "1h", "message is required"},
		{"message too large", strings.Repeat("a", 1024*1024+1), "1h", "message too large"},
		{"invalid ttl", "hello world", "30s", "invalid TTL format"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := echo.New()
			form := make(url.Values)
			form.Set("msg", tt.msg)
			form.Set("ttl", tt.ttl)

			req := httptest.NewRequest(http.MethodPost, "/secret", strings.NewReader(form.Encode()))
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
			rec := httptest.NewRecorder()
			c := e.NewContext(req, rec)

			s := &FakeSecretMsgStorer{token: "testtoken"}
			h := NewSecretHandlers(s)
			err := h.CreateMsgHandler(c)

			if tt.errMessage != "" {
				var he *echo.HTTPError
				require.ErrorAs(t, err, &he)
				assert.Equal(t, http.StatusBadRequest, he.Code)
				assert.Equal(t, tt.errMessage, he.Message)
			} else {
				require.NoError(t, err)
				assert.Equal(t, http.StatusOK, rec.Code)
				assert.Equal(t, "{\"token\":\"testtoken\"}\n", rec.Body.String())
				assert.Equal(t, tt.msg, s.lastMsg)
			}
		})
	}
}

func TestCreateMsgHandlerWithFile(t *testing.T) {
	tests := []struct {
		name         string
		msg          string
		ttl          string
		fileName     string
		fileContent  []byte
		expectError  bool
		expectedCode int
		checkToken   bool
		checkFile    bool
	}{
		{
			name:         "valid message with file",
			msg:          "secret message",
			ttl:          "1h",
			fileName:     "test.txt",
			fileContent:  []byte("file content"),
			expectError:  false,
			expectedCode: http.StatusOK,
			checkToken:   true,
			checkFile:    true,
		},
		{
			name:         "valid message with file, no TTL",
			msg:          "secret message",
			ttl:          "",
			fileName:     "document.pdf",
			fileContent:  []byte("PDF content here"),
			expectError:  false,
			expectedCode: http.StatusOK,
			checkToken:   true,
			checkFile:    true,
		},
		{
			name:         "empty file should not create file token",
			msg:          "secret message",
			ttl:          "1h",
			fileName:     "empty.txt",
			fileContent:  []byte{},
			expectError:  false,
			expectedCode: http.StatusOK,
			checkToken:   true,
			checkFile:    false,
		},
		{
			name:         "file with path traversal",
			msg:          "secret message",
			ttl:          "1h",
			fileName:     "../etc/passwd",
			fileContent:  []byte("malicious"),
			expectError:  true,
			expectedCode: http.StatusBadRequest,
		},
		{
			name:         "file with slash in name",
			msg:          "secret message",
			ttl:          "1h",
			fileName:     "path/to/file.txt",
			fileContent:  []byte("content"),
			expectError:  true,
			expectedCode: http.StatusBadRequest,
		},
		{
			name:         "file too big",
			msg:          "secret message",
			ttl:          "1h",
			fileName:     "bigfile.txt",
			fileContent:  make([]byte, 50*1024*1024+1), // 50MB + 1 byte
			expectError:  true,
			expectedCode: http.StatusBadRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create multipart form
			body := &bytes.Buffer{}
			writer := multipart.NewWriter(body)

			// Add message field
			err := writer.WriteField("msg", tt.msg)
			assert.NoError(t, err)

			// Add TTL field if provided
			if tt.ttl != "" {
				err = writer.WriteField("ttl", tt.ttl)
				assert.NoError(t, err)
			}

			// Add file field
			part, err := writer.CreateFormFile("file", tt.fileName)
			assert.NoError(t, err)
			_, err = part.Write(tt.fileContent)
			assert.NoError(t, err)

			err = writer.Close()
			assert.NoError(t, err)

			// Create request
			e := echo.New()
			req := httptest.NewRequest(http.MethodPost, "/secret", body)
			req.Header.Set(echo.HeaderContentType, writer.FormDataContentType())
			rec := httptest.NewRecorder()
			c := e.NewContext(req, rec)

			// Create fake store that returns tokens
			s := &FakeSecretMsgStorer{token: "msg-token-123"}
			h := NewSecretHandlers(s)

			// Execute handler
			handlerErr := h.CreateMsgHandler(c)

			if tt.expectError {
				var he *echo.HTTPError
				require.ErrorAs(t, handlerErr, &he)
				assert.Equal(t, tt.expectedCode, he.Code)
			} else {
				require.NoError(t, handlerErr)
				assert.Equal(t, tt.expectedCode, rec.Code)

				// Parse response
				var response TokenResponse
				err := json.Unmarshal(rec.Body.Bytes(), &response)
				require.NoError(t, err)

				if tt.checkToken {
					assert.Equal(t, "msg-token-123", response.Token)
					assert.Equal(t, tt.msg, s.lastMsg)
				}

				if tt.checkFile {
					assert.NotEmpty(t, response.FileToken)
					assert.Equal(t, tt.fileName, response.FileName)
				} else {
					assert.Empty(t, response.FileToken)
					assert.Empty(t, response.FileName)
				}
			}
		})
	}
}

// TestCreateMsgHandlerDoesNotLeakStoreErrors pins finding #3 from the
// security review: when the Vault store fails on the file-upload path,
// the raw backend error must not be reflected into the HTTP response —
// the client sees a constant message, the raw error goes to the server log.
func TestCreateMsgHandlerDoesNotLeakStoreErrors(t *testing.T) {
	rawErr := errors.New("vault: 1 error occurred:\n\t* permission denied to cubbyhole/secret")

	newFileRequest := func(t *testing.T) echo.Context {
		t.Helper()
		body := &bytes.Buffer{}
		writer := multipart.NewWriter(body)
		assert.NoError(t, writer.WriteField("msg", "secret message"))
		part, err := writer.CreateFormFile("file", "upload.txt")
		assert.NoError(t, err)
		_, err = part.Write([]byte("file content"))
		assert.NoError(t, err)
		assert.NoError(t, writer.Close())

		e := echo.New()
		req := httptest.NewRequest(http.MethodPost, "/secret", body)
		req.Header.Set(echo.HeaderContentType, writer.FormDataContentType())
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)
		return c
	}

	t.Run("file store failure returns constant message", func(t *testing.T) {
		c := newFileRequest(t)
		s := &FakeSecretMsgStorer{token: "tok", failOnCall: 1, failErr: rawErr}
		err := NewSecretHandlers(s).CreateMsgHandler(c)

		if assert.IsType(t, &echo.HTTPError{}, err) {
			httpErr := err.(*echo.HTTPError)
			assert.Equal(t, http.StatusInternalServerError, httpErr.Code)
			assert.Equal(t, "failed to store secret", httpErr.Message)
			assert.NotContains(t, httpErr.Message, "vault:")
			assert.NotContains(t, httpErr.Message, "cubbyhole")
		}
	})

	t.Run("message store failure returns constant message", func(t *testing.T) {
		c := newFileRequest(t)
		s := &FakeSecretMsgStorer{token: "tok", failOnCall: 2, failErr: rawErr}
		err := NewSecretHandlers(s).CreateMsgHandler(c)

		if assert.IsType(t, &echo.HTTPError{}, err) {
			httpErr := err.(*echo.HTTPError)
			assert.Equal(t, http.StatusInternalServerError, httpErr.Code)
			assert.Equal(t, "failed to store secret", httpErr.Message)
			assert.NotContains(t, httpErr.Message, "vault:")
		}
	})
}
