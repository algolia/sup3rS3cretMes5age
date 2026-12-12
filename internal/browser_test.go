//go:build browser

package internal

import (
	"net/http/httptest"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestBrowser keeps Vault in-process and binds HTTP only to loopback.
// No credentials or external Vault configuration are needed.
func TestBrowser(t *testing.T) {
	ln, c := createTestVault(t)
	t.Cleanup(func() { _ = ln.Close() })
	const prefix = "cubbyhole/"
	v, err := NewVault(t.Context(), c.Address(), prefix, c.Token())
	require.NoError(t, err)
	t.Chdir("../web")
	server := httptest.NewServer(NewServer(conf{VaultPrefix: prefix}, NewSecretHandlers(v)).handler())
	t.Cleanup(server.Close)

	cmd := exec.CommandContext(t.Context(), "node", "../tests/browser.cjs", server.URL)
	out, err := cmd.CombinedOutput()
	t.Log(string(out))
	require.NoError(t, err)
}
