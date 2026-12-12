// Package internal contains the core business logic for the sup3rS3cretMes5age application,
// including configuration management, HTTP handlers, server setup, and Vault integration.
package internal

import (
	"log"
	"net"
	"os"
	"strconv"
	"strings"
)

// conf holds the application configuration settings loaded from environment variables.
// It includes HTTP/HTTPS binding addresses, TLS configuration, and Vault storage prefix.
type conf struct {
	// HttpBindingAddress is the HTTP server binding address (e.g., ":8080").
	HttpBindingAddress string
	// HttpsBindingAddress is the HTTPS server binding address (e.g., ":443").
	HttpsBindingAddress string
	// HttpsRedirectEnabled determines whether HTTP requests should redirect to HTTPS.
	HttpsRedirectEnabled bool
	// TLSAutoDomain is the domain for automatic Let's Encrypt TLS certificate generation.
	TLSAutoDomain string
	// TLSCertFilepath is the path to a manual TLS certificate file.
	TLSCertFilepath string
	// TLSCertKeyFilepath is the path to a manual TLS certificate key file.
	TLSCertKeyFilepath string
	// VaultPrefix is the Vault storage path prefix (defaults to "cubbyhole/").
	VaultPrefix string
	// VaultChildTokenPolicies are the policies attached to each one-time token
	// handed to a message recipient (defaults to ["default"]). They must not
	// include a policy that can mint tokens.
	VaultChildTokenPolicies []string
	// AllowedOrigins is the list of allowed CORS origins.
	AllowedOrigins []string
	// TrustedProxies is the list of proxy networks (IP or CIDR) whose
	// X-Forwarded-For headers may be used to identify clients for rate
	// limiting. Empty (the default) means headers are never trusted.
	TrustedProxies []*net.IPNet
	// MaxFileBytes limits the raw attachment size. Zero disables this limit.
	MaxFileBytes int64
	// FragmentLinks enables generation of links with tokens in the URL fragment.
	FragmentLinks bool
}

// Environment variable names for application configuration.
const (
	// HttpBindingAddressVarenv is the environment variable for HTTP binding address.
	HttpBindingAddressVarenv = "SUPERSECRETMESSAGE_HTTP_BINDING_ADDRESS"
	// HttpsBindingAddressVarenv is the environment variable for HTTPS binding address.
	HttpsBindingAddressVarenv = "SUPERSECRETMESSAGE_HTTPS_BINDING_ADDRESS"
	// HttpsRedirectEnabledVarenv is the environment variable to enable HTTPS redirect.
	HttpsRedirectEnabledVarenv = "SUPERSECRETMESSAGE_HTTPS_REDIRECT_ENABLED"
	// TLSAutoDomainVarenv is the environment variable for automatic TLS domain.
	TLSAutoDomainVarenv = "SUPERSECRETMESSAGE_TLS_AUTO_DOMAIN"
	// TLSCertFilepathVarenv is the environment variable for manual TLS certificate path.
	TLSCertFilepathVarenv = "SUPERSECRETMESSAGE_TLS_CERT_FILEPATH"
	// TLSCertKeyFilepathVarenv is the environment variable for manual TLS key path.
	TLSCertKeyFilepathVarenv = "SUPERSECRETMESSAGE_TLS_CERT_KEY_FILEPATH"
	// VaultPrefixenv is the environment variable for Vault storage prefix.
	VaultPrefixenv = "SUPERSECRETMESSAGE_VAULT_PREFIX"
	// VaultChildTokenPoliciesenv is the environment variable for the policies
	// attached to one-time message tokens (comma-separated).
	VaultChildTokenPoliciesenv = "SUPERSECRETMESSAGE_VAULT_CHILD_TOKEN_POLICIES"
	// AllowedOriginsVarenv is the environment variable for allowed CORS origins.
	AllowedOriginsVarenv = "SUPERSECRETMESSAGE_ALLOWED_ORIGINS"
	// TrustedProxiesVarenv is the environment variable for the trusted proxy networks.
	TrustedProxiesVarenv = "SUPERSECRETMESSAGE_TRUSTED_PROXIES"
	// MaxFileBytesVarenv is the environment variable for the optional attachment limit.
	MaxFileBytesVarenv = "SUPERSECRETMESSAGE_MAX_FILE_BYTES"
	// FragmentLinksVarenv is the environment variable for fragment link generation.
	FragmentLinksVarenv = "SUPERSECRETMESSAGE_FRAGMENT_LINKS"
)

// LoadConfig loads and validates application configuration from environment variables.
// It validates TLS configuration mutual exclusivity, ensures required bindings are set,
// and sets default values where appropriate. Exits with fatal error on invalid configuration.
func LoadConfig() conf {
	var cnf conf

	cnf.HttpBindingAddress = os.Getenv(HttpBindingAddressVarenv)
	cnf.HttpsBindingAddress = os.Getenv(HttpsBindingAddressVarenv)
	cnf.HttpsRedirectEnabled = strings.ToLower(os.Getenv(HttpsRedirectEnabledVarenv)) == "true"
	cnf.TLSAutoDomain = os.Getenv(TLSAutoDomainVarenv)
	cnf.TLSCertFilepath = os.Getenv(TLSCertFilepathVarenv)
	cnf.TLSCertKeyFilepath = os.Getenv(TLSCertKeyFilepathVarenv)
	cnf.VaultPrefix = os.Getenv(VaultPrefixenv)
	cnf.AllowedOrigins = strings.Split(os.Getenv(AllowedOriginsVarenv), ",")

	if cnf.TLSAutoDomain != "" && (cnf.TLSCertFilepath != "" || cnf.TLSCertKeyFilepath != "") {
		log.Fatalf("Auto TLS (%s) is mutually exclusive with manual TLS (%s and %s)", TLSAutoDomainVarenv,
			TLSCertFilepathVarenv, TLSCertKeyFilepathVarenv)
	}

	if (cnf.TLSCertFilepath != "" && cnf.TLSCertKeyFilepath == "") ||
		(cnf.TLSCertFilepath == "" && cnf.TLSCertKeyFilepath != "") {
		log.Fatalf("Both certificate filepath (%s) and certificate key filepath (%s) must be set when using manual TLS",
			TLSCertFilepathVarenv, TLSCertKeyFilepathVarenv)
	}

	if cnf.HttpsBindingAddress == "" && (cnf.TLSAutoDomain != "" || cnf.TLSCertFilepath != "") {
		log.Fatalf("HTTPS binding address (%s) must be set when using either auto TLS (%s) or manual TLS (%s and %s)",
			HttpsBindingAddressVarenv, TLSAutoDomainVarenv, TLSCertFilepathVarenv, TLSCertKeyFilepathVarenv)
	}

	if cnf.HttpBindingAddress == "" && cnf.TLSAutoDomain == "" && cnf.TLSCertFilepath == "" {
		log.Fatalf("HTTP binding address (%s) must be set if auto TLS (%s) and manual TLS (%s and %s) are both disabled",
			HttpBindingAddressVarenv, TLSAutoDomainVarenv, TLSCertFilepathVarenv, TLSCertKeyFilepathVarenv)
	}

	if cnf.HttpsBindingAddress != "" && cnf.TLSAutoDomain == "" && cnf.TLSCertFilepath == "" {
		log.Fatalf("HTTPS binding address (%s) is set but neither auto TLS (%s) nor manual TLS (%s and %s) are enabled",
			HttpsBindingAddressVarenv, TLSAutoDomainVarenv, TLSCertFilepathVarenv, TLSCertKeyFilepathVarenv)
	}

	if cnf.VaultPrefix == "" {
		cnf.VaultPrefix = "cubbyhole/"
	}

	for _, policy := range strings.Split(os.Getenv(VaultChildTokenPoliciesenv), ",") {
		if policy = strings.TrimSpace(policy); policy != "" {
			cnf.VaultChildTokenPolicies = append(cnf.VaultChildTokenPolicies, policy)
		}
	}
	if len(cnf.VaultChildTokenPolicies) == 0 {
		cnf.VaultChildTokenPolicies = []string{"default"}
	}

	cnf.TrustedProxies = parseTrustedProxies(os.Getenv(TrustedProxiesVarenv))
	cnf.FragmentLinks = strings.EqualFold(os.Getenv(FragmentLinksVarenv), "true")
	if raw := os.Getenv(MaxFileBytesVarenv); raw != "" {
		limit, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || limit < 0 {
			log.Fatalf("%s must be a non-negative integer", MaxFileBytesVarenv)
		}
		cnf.MaxFileBytes = limit
	}

	log.Println("[INFO] HTTP Binding Address:", cnf.HttpBindingAddress)
	log.Println("[INFO] HTTPS Binding Address:", cnf.HttpsBindingAddress)
	log.Println("[INFO] HTTPS Redirect enabled:", cnf.HttpsRedirectEnabled)
	log.Println("[INFO] TLS Auto Domain:", cnf.TLSAutoDomain)
	log.Println("[INFO] TLS Cert Filepath:", cnf.TLSCertFilepath)
	log.Println("[INFO] TLS Cert Key Filepath:", cnf.TLSCertKeyFilepath)
	log.Println("[INFO] Vault prefix:", cnf.VaultPrefix)
	log.Println("[INFO] Allowed Origins:", cnf.AllowedOrigins)
	if len(cnf.TrustedProxies) == 0 {
		log.Println("[INFO] Trusted Proxies: none (client headers are ignored for rate limiting)")
	} else {
		log.Println("[INFO] Trusted Proxies:", os.Getenv(TrustedProxiesVarenv))
	}

	return cnf
}

// parseTrustedProxies parses a comma-separated list of IP addresses or CIDR
// networks into IPNet values. An empty string yields nil (no trusted proxies:
// X-Forwarded-For is never honored). A bare IP is treated as a single-host
// network. Invalid entries are fatal — a silently dropped entry could turn a
// trusted proxy into an untrusted one and break the client identification.
func parseTrustedProxies(raw string) []*net.IPNet {
	if strings.TrimSpace(raw) == "" {
		return nil
	}

	var networks []*net.IPNet
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if !strings.Contains(entry, "/") {
			// Bare IP: single-host network (IPv4 /32 or IPv6 /128).
			if strings.Contains(entry, ":") {
				entry += "/128"
			} else {
				entry += "/32"
			}
		}
		_, network, err := net.ParseCIDR(entry)
		if err != nil {
			log.Fatalf("Invalid entry %q in %s: %v", entry, TrustedProxiesVarenv, err)
		}
		networks = append(networks, network)
	}
	return networks
}
