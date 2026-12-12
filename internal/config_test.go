package internal

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLoadConfig(t *testing.T) {
	_ = os.Setenv(HttpBindingAddressVarenv, ":8080")
	_ = os.Setenv(VaultPrefixenv, "cubbyhole/")
	_ = os.Setenv(AllowedOriginsVarenv, "http://localhost,https://example.com")
	defer func() {
		_ = os.Unsetenv(HttpBindingAddressVarenv)
		_ = os.Unsetenv(VaultPrefixenv)
		_ = os.Unsetenv(AllowedOriginsVarenv)
	}()

	cnf := LoadConfig()

	assert.Equal(t, ":8080", cnf.HttpBindingAddress)
	assert.Equal(t, "cubbyhole/", cnf.VaultPrefix)
	assert.False(t, cnf.HttpsRedirectEnabled)
	assert.Equal(t, []string{"http://localhost", "https://example.com"}, cnf.AllowedOrigins)
}

func TestLoadConfigMaxFileBytes(t *testing.T) {
	t.Setenv(HttpBindingAddressVarenv, ":8080")
	for _, tc := range []struct {
		raw  string
		want int64
	}{
		{"", 0},
		{"0", 0},
		{"786432", 786432},
	} {
		t.Setenv(MaxFileBytesVarenv, tc.raw)
		assert.Equal(t, tc.want, LoadConfig().MaxFileBytes)
	}
}

func TestLoadConfigFragmentLinks(t *testing.T) {
	t.Setenv(HttpBindingAddressVarenv, ":8080")
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		{"", false},
		{"false", false},
		{"true", true},
	} {
		t.Setenv(FragmentLinksVarenv, tc.raw)
		assert.Equal(t, tc.want, LoadConfig().FragmentLinks)
	}
}
