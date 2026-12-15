package config_test

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/abn/relay/internal/config"
)

func env(pairs map[string]string) func(string) string {
	return func(key string) string { return pairs[key] }
}

func TestLoadRequiresDatabaseURL(t *testing.T) {
	_, err := config.Load(env(nil))
	if err == nil {
		t.Fatal("want an error when RELAY_DATABASE_URL is unset, got nil")
	}
	if !strings.Contains(err.Error(), "RELAY_DATABASE_URL") {
		t.Fatalf("error should name the missing variable, got %q", err)
	}
}

func TestLoadAppliesDefaults(t *testing.T) {
	got, err := config.Load(env(map[string]string{
		"RELAY_DATABASE_URL": "postgres://localhost/relay",
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.ListenAddr != ":8090" {
		t.Errorf("ListenAddr = %q, want \":8090\"", got.ListenAddr)
	}
	if got.ExecutorDeadline != 30*time.Second {
		t.Errorf("ExecutorDeadline = %v, want 30s", got.ExecutorDeadline)
	}
}

func TestLoadRejectsUnparsableDeadline(t *testing.T) {
	_, err := config.Load(env(map[string]string{
		"RELAY_DATABASE_URL":      "postgres://localhost/relay",
		"RELAY_EXECUTOR_DEADLINE": "half a minute",
	}))
	if err == nil {
		t.Fatal("want an error for an unparsable duration, got nil")
	}
}

func TestLoadReportsEveryProblemAtOnce(t *testing.T) {
	_, err := config.Load(env(map[string]string{
		"RELAY_EXECUTOR_DEADLINE": "nonsense",
	}))
	if err == nil {
		t.Fatal("want an error, got nil")
	}
	msg := err.Error()
	if !strings.Contains(msg, "RELAY_DATABASE_URL") ||
		!strings.Contains(msg, "RELAY_EXECUTOR_DEADLINE") {
		t.Fatalf("want both problems reported, got %q", msg)
	}
}

func TestLoadInternalSecretUnset(t *testing.T) {
	got, err := config.Load(env(map[string]string{
		"RELAY_DATABASE_URL": "postgres://localhost/relay",
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.InternalSecret != "" {
		t.Errorf("InternalSecret = %q, want empty string when unset", got.InternalSecret)
	}

	// When auth is enabled, RELAY_INTERNAL_SECRET is required.
	_, err = config.Load(env(map[string]string{
		"RELAY_DATABASE_URL":  "postgres://localhost/relay",
		"RELAY_OIDC_ISSUER":   "https://issuer.example.com",
		"RELAY_OIDC_AUDIENCE": "aud",
	}))
	if err == nil {
		t.Fatal("want error when auth enabled but internal secret unset")
	}
	if !strings.Contains(err.Error(), "RELAY_INTERNAL_SECRET") {
		t.Fatalf("error should mention RELAY_INTERNAL_SECRET, got %q", err)
	}
}

func TestLoadOIDCRequiresAudience(t *testing.T) {
	_, err := config.Load(env(map[string]string{
		"RELAY_DATABASE_URL": "postgres://localhost/relay",
		"RELAY_OIDC_ISSUER":  "https://issuer.example.com",
	}))
	if err == nil {
		t.Fatal("want error when RELAY_OIDC_ISSUER is set without RELAY_OIDC_AUDIENCE")
	}
	if !strings.Contains(err.Error(), "RELAY_OIDC_AUDIENCE") {
		t.Fatalf("error should name missing RELAY_OIDC_AUDIENCE, got %q", err)
	}
}

func TestLoadTLSConfiguration(t *testing.T) {
	t.Run("both cert and key set", func(t *testing.T) {
		got, err := config.Load(env(map[string]string{
			"RELAY_DATABASE_URL":  "postgres://localhost/relay",
			"RELAY_TLS_CERT_FILE": "/path/to/cert.pem",
			"RELAY_TLS_KEY_FILE":  "/path/to/key.pem",
			"RELAY_PEER_SCHEME":   "https",
		}))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.TLSCertFile != "/path/to/cert.pem" {
			t.Errorf("expected TLSCertFile %q, got %q", "/path/to/cert.pem", got.TLSCertFile)
		}
		if got.TLSKeyFile != "/path/to/key.pem" {
			t.Errorf("expected TLSKeyFile %q, got %q", "/path/to/key.pem", got.TLSKeyFile)
		}
		if got.PeerScheme != "https" {
			t.Errorf("expected PeerScheme https, got %q", got.PeerScheme)
		}
	})

	t.Run("only cert set fails", func(t *testing.T) {
		_, err := config.Load(env(map[string]string{
			"RELAY_DATABASE_URL":  "postgres://localhost/relay",
			"RELAY_TLS_CERT_FILE": "/path/to/cert.pem",
		}))
		if err == nil {
			t.Fatal("expected error when only cert file is set, got nil")
		}
		if !strings.Contains(err.Error(), "both RELAY_TLS_CERT_FILE and RELAY_TLS_KEY_FILE must be set") {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("only key set fails", func(t *testing.T) {
		_, err := config.Load(env(map[string]string{
			"RELAY_DATABASE_URL": "postgres://localhost/relay",
			"RELAY_TLS_KEY_FILE": "/path/to/key.pem",
		}))
		if err == nil {
			t.Fatal("expected error when only key file is set, got nil")
		}
		if !strings.Contains(err.Error(), "both RELAY_TLS_CERT_FILE and RELAY_TLS_KEY_FILE must be set") {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}

func TestLoadTrustedProxyCIDRs(t *testing.T) {
	got, err := config.Load(env(map[string]string{
		"RELAY_DATABASE_URL":         "postgres://localhost/relay",
		"RELAY_INTERNAL_SECRET":      "internal-secret",
		"RELAY_TRUSTED_PROXY_CIDRS":  " 10.0.0.0/8, 192.168.1.10 , ::1 ",
		"RELAY_TRUSTED_PROXY_SECRET": "proxy-secret",
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !got.AuthEnabled() {
		t.Fatal("AuthEnabled = false, want true when trusted proxy CIDRs are configured")
	}
	want := []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("192.168.1.10/32"),
		netip.MustParsePrefix("::1/128"),
	}
	if len(got.TrustedProxyCIDRs) != len(want) {
		t.Fatalf("TrustedProxyCIDRs = %v, want %v", got.TrustedProxyCIDRs, want)
	}
	for i := range want {
		if got.TrustedProxyCIDRs[i] != want[i] {
			t.Errorf("TrustedProxyCIDRs[%d] = %v, want %v", i, got.TrustedProxyCIDRs[i], want[i])
		}
	}
	if got.TrustedProxySecret != "proxy-secret" {
		t.Errorf("TrustedProxySecret = %q, want proxy-secret", got.TrustedProxySecret)
	}
}

func TestLoadTrustedProxyMappedIPv6CIDR(t *testing.T) {
	got, err := config.Load(env(map[string]string{
		"RELAY_DATABASE_URL":        "postgres://localhost/relay",
		"RELAY_INTERNAL_SECRET":     "internal-secret",
		"RELAY_TRUSTED_PROXY_CIDRS": "::ffff:192.0.2.0/120, ::ffff:198.51.100.7",
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := []netip.Prefix{
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("198.51.100.7/32"),
	}
	if len(got.TrustedProxyCIDRs) != len(want) {
		t.Fatalf("TrustedProxyCIDRs = %v, want %v", got.TrustedProxyCIDRs, want)
	}
	for i := range want {
		if got.TrustedProxyCIDRs[i] != want[i] {
			t.Errorf("TrustedProxyCIDRs[%d] = %v, want %v", i, got.TrustedProxyCIDRs[i], want[i])
		}
	}
}

func TestLoadRejectsUnmappableIPv4InIPv6Prefix(t *testing.T) {
	_, err := config.Load(env(map[string]string{
		"RELAY_DATABASE_URL":        "postgres://localhost/relay",
		"RELAY_INTERNAL_SECRET":     "internal-secret",
		"RELAY_TRUSTED_PROXY_CIDRS": "::ffff:192.0.2.0/64",
	}))
	if err == nil {
		t.Fatal("want error for IPv4-mapped IPv6 CIDR shorter than /96")
	}
	if !strings.Contains(err.Error(), "RELAY_TRUSTED_PROXY_CIDRS") ||
		!strings.Contains(err.Error(), "IPv4-mapped IPv6 CIDR") {
		t.Fatalf("error should clearly name the mapped CIDR problem, got %q", err)
	}
}

func TestLoadTrustedProxySecretTrimmed(t *testing.T) {
	got, err := config.Load(env(map[string]string{
		"RELAY_DATABASE_URL":         "postgres://localhost/relay",
		"RELAY_INTERNAL_SECRET":      "internal-secret",
		"RELAY_TRUSTED_PROXY_CIDRS":  "10.0.0.0/8",
		"RELAY_TRUSTED_PROXY_SECRET": " \tproxy-secret\n",
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.TrustedProxySecret != "proxy-secret" {
		t.Errorf("TrustedProxySecret = %q, want trimmed proxy-secret", got.TrustedProxySecret)
	}
}

func TestLoadRejectsWhitespaceOnlyTrustedProxySecret(t *testing.T) {
	_, err := config.Load(env(map[string]string{
		"RELAY_DATABASE_URL":         "postgres://localhost/relay",
		"RELAY_INTERNAL_SECRET":      "internal-secret",
		"RELAY_TRUSTED_PROXY_CIDRS":  "10.0.0.0/8",
		"RELAY_TRUSTED_PROXY_SECRET": " \t\n",
	}))
	if err == nil {
		t.Fatal("want error for whitespace-only RELAY_TRUSTED_PROXY_SECRET")
	}
	if !strings.Contains(err.Error(), "RELAY_TRUSTED_PROXY_SECRET") ||
		!strings.Contains(err.Error(), "whitespace-only") {
		t.Fatalf("error should clearly name the whitespace-only secret, got %q", err)
	}
}

func TestLoadRejectsInvalidTrustedProxyCIDR(t *testing.T) {
	for _, raw := range []string{"10.0.0.0/33", "not-an-address", "10.0.0.0/8, "} {
		t.Run(raw, func(t *testing.T) {
			_, err := config.Load(env(map[string]string{
				"RELAY_DATABASE_URL":        "postgres://localhost/relay",
				"RELAY_INTERNAL_SECRET":     "internal-secret",
				"RELAY_TRUSTED_PROXY_CIDRS": raw,
			}))
			if err == nil {
				t.Fatal("want error for malformed trusted proxy CIDR entry, got nil")
			}
			if !strings.Contains(err.Error(), "RELAY_TRUSTED_PROXY_CIDRS") {
				t.Fatalf("error should name RELAY_TRUSTED_PROXY_CIDRS, got %q", err)
			}
		})
	}
}

func TestLoadRejectsTrustedProxySecretWithoutCIDRs(t *testing.T) {
	_, err := config.Load(env(map[string]string{
		"RELAY_DATABASE_URL":         "postgres://localhost/relay",
		"RELAY_TRUSTED_PROXY_SECRET": "proxy-secret",
	}))
	if err == nil {
		t.Fatal("want error when RELAY_TRUSTED_PROXY_SECRET is set without RELAY_TRUSTED_PROXY_CIDRS")
	}
	if !strings.Contains(err.Error(), "RELAY_TRUSTED_PROXY_SECRET") ||
		!strings.Contains(err.Error(), "RELAY_TRUSTED_PROXY_CIDRS") {
		t.Fatalf("error should name both proxy variables, got %q", err)
	}
}

func TestLoadProxyOnlyAuthEnabled(t *testing.T) {
	got, err := config.Load(env(map[string]string{
		"RELAY_DATABASE_URL":        "postgres://localhost/relay",
		"RELAY_INTERNAL_SECRET":     "internal-secret",
		"RELAY_TRUSTED_PROXY_CIDRS": "10.0.0.0/8",
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !got.AuthEnabled() {
		t.Fatal("AuthEnabled = false, want true for proxy-only auth")
	}
	if got.OIDCIssuer != "" || got.OIDCAudience != "" {
		t.Errorf("OIDC config = (%q, %q), want empty", got.OIDCIssuer, got.OIDCAudience)
	}
}

func TestLoadProxyAuthRequiresInternalSecret(t *testing.T) {
	_, err := config.Load(env(map[string]string{
		"RELAY_DATABASE_URL":        "postgres://localhost/relay",
		"RELAY_TRUSTED_PROXY_CIDRS": "10.0.0.0/8",
	}))
	if err == nil {
		t.Fatal("want error when proxy auth is enabled without RELAY_INTERNAL_SECRET")
	}
	if !strings.Contains(err.Error(), "RELAY_INTERNAL_SECRET") {
		t.Fatalf("error should mention RELAY_INTERNAL_SECRET, got %q", err)
	}
}

func TestLoadOIDCBrowserLoginConfig(t *testing.T) {
	got, err := config.Load(env(map[string]string{
		"RELAY_DATABASE_URL":       "postgres://localhost/relay",
		"RELAY_INTERNAL_SECRET":    "internal-secret",
		"RELAY_OIDC_ISSUER":        "https://idp.example.org",
		"RELAY_OIDC_AUDIENCE":      "relay-api",
		"RELAY_OIDC_CLIENT_ID":     "relay-browser",
		"RELAY_OIDC_CLIENT_SECRET": "client-secret",
		"RELAY_PUBLIC_URL":         "https://relay.example.org/",
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !got.AuthEnabled() {
		t.Fatal("AuthEnabled = false, want true")
	}
	if got.OIDCClientID != "relay-browser" || got.OIDCClientSecret != "client-secret" {
		t.Errorf("browser client config = (%q, %q), want relay-browser and client-secret", got.OIDCClientID, got.OIDCClientSecret)
	}
	if got.PublicURL != "https://relay.example.org" {
		t.Errorf("PublicURL = %q, want https://relay.example.org", got.PublicURL)
	}
}

func TestLoadOIDCBrowserLoginRequiresIssuerAndPublicURL(t *testing.T) {
	t.Run("missing issuer", func(t *testing.T) {
		_, err := config.Load(env(map[string]string{
			"RELAY_DATABASE_URL":    "postgres://localhost/relay",
			"RELAY_INTERNAL_SECRET": "internal-secret",
			"RELAY_OIDC_CLIENT_ID":  "relay-browser",
			"RELAY_PUBLIC_URL":      "https://relay.example.org",
		}))
		if err == nil {
			t.Fatal("want error when RELAY_OIDC_CLIENT_ID is set without RELAY_OIDC_ISSUER")
		}
		if !strings.Contains(err.Error(), "RELAY_OIDC_ISSUER") {
			t.Fatalf("error should mention RELAY_OIDC_ISSUER, got %q", err)
		}
	})

	t.Run("missing public URL", func(t *testing.T) {
		_, err := config.Load(env(map[string]string{
			"RELAY_DATABASE_URL":    "postgres://localhost/relay",
			"RELAY_INTERNAL_SECRET": "internal-secret",
			"RELAY_OIDC_ISSUER":     "https://idp.example.org",
			"RELAY_OIDC_AUDIENCE":   "relay-api",
			"RELAY_OIDC_CLIENT_ID":  "relay-browser",
		}))
		if err == nil {
			t.Fatal("want error when RELAY_OIDC_CLIENT_ID is set without RELAY_PUBLIC_URL")
		}
		if !strings.Contains(err.Error(), "RELAY_PUBLIC_URL") {
			t.Fatalf("error should mention RELAY_PUBLIC_URL, got %q", err)
		}
	})
}

func TestLoadCanonicalizesPublicURL(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{raw: "https://Relay.Example.ORG:443/", want: "https://relay.example.org"},
		{raw: "http://Relay.Example.ORG:80/console/", want: "http://relay.example.org/console"},
		{raw: "https://relay.example.org:8443/", want: "https://relay.example.org:8443"},
	}
	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			got, err := config.Load(env(map[string]string{
				"RELAY_DATABASE_URL":    "postgres://localhost/relay",
				"RELAY_INTERNAL_SECRET": "internal-secret",
				"RELAY_PUBLIC_URL":      tc.raw,
			}))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got.PublicURL != tc.want {
				t.Errorf("PublicURL = %q, want %q", got.PublicURL, tc.want)
			}
		})
	}
}

func TestLoadRejectsInvalidPublicURL(t *testing.T) {
	invalid := []string{
		"ftp://relay.example.org",
		"https://",
		"https://relay.example.org?tenant=1",
		"https://relay.example.org#fragment",
		"https://relay.example.org/#fragment",
		"https://relay.example.org#",
		"https://relay.example.org/#",
		"https://relay.example.org?",
	}
	for _, raw := range invalid {
		t.Run(raw, func(t *testing.T) {
			_, err := config.Load(env(map[string]string{
				"RELAY_DATABASE_URL":    "postgres://localhost/relay",
				"RELAY_INTERNAL_SECRET": "internal-secret",
				"RELAY_PUBLIC_URL":      raw,
			}))
			if err == nil {
				t.Fatal("want error for malformed RELAY_PUBLIC_URL")
			}
			if !strings.Contains(err.Error(), "RELAY_PUBLIC_URL") {
				t.Fatalf("error should mention RELAY_PUBLIC_URL, got %q", err)
			}
		})
	}
}

func TestLoadProxyLogoutURL(t *testing.T) {
	const queryURL = "https://gateway.example.org/logout?client_id=relay&post_logout_redirect_uri=https%3A%2F%2Frelay.example.org"
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{name: "https with query", raw: queryURL, want: queryURL},
		{name: "trimmed http with query", raw: " \thttp://gateway.example.org/logout?tenant=1\n", want: "http://gateway.example.org/logout?tenant=1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := config.Load(env(map[string]string{
				"RELAY_DATABASE_URL":        "postgres://localhost/relay",
				"RELAY_INTERNAL_SECRET":     "internal-secret",
				"RELAY_TRUSTED_PROXY_CIDRS": "10.0.0.0/8",
				"RELAY_PROXY_LOGOUT_URL":    tc.raw,
			}))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got.ProxyLogoutURL != tc.want {
				t.Errorf("ProxyLogoutURL = %q, want %q", got.ProxyLogoutURL, tc.want)
			}
		})
	}

	got, err := config.Load(env(map[string]string{
		"RELAY_DATABASE_URL":        "postgres://localhost/relay",
		"RELAY_INTERNAL_SECRET":     "internal-secret",
		"RELAY_TRUSTED_PROXY_CIDRS": "10.0.0.0/8",
	}))
	if err != nil {
		t.Fatalf("Load without logout URL: %v", err)
	}
	if got.ProxyLogoutURL != "" {
		t.Errorf("ProxyLogoutURL = %q, want empty when unset", got.ProxyLogoutURL)
	}
}

func TestLoadRejectsInvalidProxyLogoutURL(t *testing.T) {
	invalid := []string{
		" \t\n",
		"://bad",
		"https://%",
		"ftp://gateway.example.org/logout",
		"javascript:alert(1)",
		"https:///logout",
		"//gateway.example.org/logout",
		"https://user:pass@gateway.example.org/logout",
		"https://user@gateway.example.org/logout",
	}
	for _, raw := range invalid {
		t.Run(raw, func(t *testing.T) {
			_, err := config.Load(env(map[string]string{
				"RELAY_DATABASE_URL":        "postgres://localhost/relay",
				"RELAY_PROXY_LOGOUT_URL":    raw,
				"RELAY_INTERNAL_SECRET":     "internal-secret",
				"RELAY_TRUSTED_PROXY_CIDRS": "10.0.0.0/8",
			}))
			if err == nil {
				t.Fatal("want error for malformed RELAY_PROXY_LOGOUT_URL")
			}
			if !strings.Contains(err.Error(), "RELAY_PROXY_LOGOUT_URL") {
				t.Fatalf("error should mention RELAY_PROXY_LOGOUT_URL, got %q", err)
			}
		})
	}
}

func TestLoadRejectsClientSecretWithoutClientID(t *testing.T) {
	_, err := config.Load(env(map[string]string{
		"RELAY_DATABASE_URL":       "postgres://localhost/relay",
		"RELAY_INTERNAL_SECRET":    "internal-secret",
		"RELAY_OIDC_CLIENT_SECRET": "client-secret",
	}))
	if err == nil {
		t.Fatal("want error when RELAY_OIDC_CLIENT_SECRET is set without RELAY_OIDC_CLIENT_ID")
	}
	if !strings.Contains(err.Error(), "RELAY_OIDC_CLIENT_SECRET") {
		t.Fatalf("error should mention RELAY_OIDC_CLIENT_SECRET, got %q", err)
	}
}
