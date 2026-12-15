// Package config loads and validates the server's environment configuration.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/abn/relay/internal/auth"
)

// Config is the fully validated server configuration.
type Config struct {
	// DatabaseURL points at Relay's database (PostgreSQL or SQLite). It is never
	// an application's system database.
	DatabaseURL string

	// Embedded indicates that Relay is running with an embedded SQLite engine.
	Embedded bool

	ListenAddr       string
	AdvertiseAddress string
	InternalSecret   string

	// OIDCIssuer, OIDCAudience, OIDCClientID, and OIDCClientSecret configure the
	// identity provider. When OIDCIssuer is set, bearer tokens are validated
	// against it. When OIDCClientID is set, browser login is enabled with that
	// client, validating ID tokens against the login client ID.
	OIDCIssuer       string
	OIDCAudience     string
	OIDCClientID     string
	OIDCClientSecret string
	PublicURL        string

	// TrustedProxyCIDRs enables trusted reverse-proxy identity headers when
	// non-empty. Only requests whose remote address matches one of the
	// prefixes may assert X-Auth-Request-* headers.
	TrustedProxyCIDRs []netip.Prefix

	// TrustedProxySecret optionally requires X-Relay-Proxy-Secret on trusted
	// proxy requests.
	TrustedProxySecret string

	// ProxyLogoutURL optionally points the console at the gateway logout
	// endpoint for trusted proxy sessions.
	ProxyLogoutURL string

	// AllowedAuthMethods restricts which HTTP authentication methods are
	// accepted. An empty slice allows every method.
	AllowedAuthMethods []auth.AuthMethod

	// ExecutorDeadline bounds every request dispatched to an executor.
	ExecutorDeadline time.Duration

	LogLevel slog.Level

	TLSCertFile string
	TLSKeyFile  string
	PeerScheme  string
}

// AuthEnabled reports whether OIDC or trusted proxy authentication is
// configured.
func (c *Config) AuthEnabled() bool {
	return c.OIDCIssuer != "" || len(c.TrustedProxyCIDRs) > 0
}

// AllowsAuthMethod reports whether method is permitted by RELAY_AUTH_METHODS.
// An unset or empty list allows every method.
func (c *Config) AllowsAuthMethod(method auth.AuthMethod) bool {
	if c == nil || len(c.AllowedAuthMethods) == 0 {
		return true
	}
	for _, allowed := range c.AllowedAuthMethods {
		if allowed == method {
			return true
		}
	}
	return false
}

// IsEmbedded reports whether Relay is configured to run with an embedded SQLite engine.
func (c *Config) IsEmbedded() bool {
	if c.Embedded {
		return true
	}
	url := c.DatabaseURL
	return strings.HasPrefix(url, "sqlite://") ||
		strings.HasPrefix(url, "sqlite:") ||
		url == ":memory:" ||
		strings.HasSuffix(url, ".db") ||
		strings.HasSuffix(url, ".sqlite") ||
		strings.HasSuffix(url, ".sqlite3")
}

const (
	defaultListenAddr       = ":8090"
	defaultExecutorDeadline = 30 * time.Second
)

// Load reads configuration through getenv, applies defaults, and validates
// the result. It reports every problem it finds, not just the first.
func Load(getenv func(string) string) (*Config, error) {
	embeddedVal := strings.ToLower(getenv("RELAY_EMBEDDED"))
	isEmbedded := embeddedVal == "true" || embeddedVal == "1"
	dbURL := getenv("RELAY_DATABASE_URL")
	if dbURL == "" && isEmbedded {
		dbURL = "sqlite://./data/relay.db"
	}

	cfg := &Config{
		DatabaseURL: dbURL,
		Embedded:    isEmbedded,
		ListenAddr:  or(getenv("RELAY_LISTEN_ADDR"), defaultListenAddr),
		// Provenance: https://docs.dbos.dev/production/hosting-conductor (confirmed 2026-09-08)
		AdvertiseAddress: or(or(getenv("RELAY_ADVERTISE_ADDRESS"), getenv("DBOS__ADVERTISE_ADDRESS")), "127.0.0.1"),
		InternalSecret:   getenv("RELAY_INTERNAL_SECRET"),
		OIDCIssuer:       getenv("RELAY_OIDC_ISSUER"),
		OIDCAudience:     getenv("RELAY_OIDC_AUDIENCE"),
		OIDCClientID:     getenv("RELAY_OIDC_CLIENT_ID"),
		OIDCClientSecret: getenv("RELAY_OIDC_CLIENT_SECRET"),
		ExecutorDeadline: defaultExecutorDeadline,
		LogLevel:         slog.LevelInfo,
		TLSCertFile:      getenv("RELAY_TLS_CERT_FILE"),
		TLSKeyFile:       getenv("RELAY_TLS_KEY_FILE"),
		PeerScheme:       or(getenv("RELAY_PEER_SCHEME"), "http"),
	}

	var problems []error

	if (cfg.TLSCertFile != "" && cfg.TLSKeyFile == "") || (cfg.TLSCertFile == "" && cfg.TLSKeyFile != "") {
		problems = append(problems, errors.New("both RELAY_TLS_CERT_FILE and RELAY_TLS_KEY_FILE must be set to enable TLS"))
	}

	if cfg.DatabaseURL == "" {
		problems = append(problems, errors.New("RELAY_DATABASE_URL is required"))
	}

	if cfg.OIDCIssuer != "" && cfg.OIDCAudience == "" {
		problems = append(problems, errors.New("RELAY_OIDC_AUDIENCE is required when RELAY_OIDC_ISSUER is set"))
	}

	publicURLRaw := strings.TrimSpace(getenv("RELAY_PUBLIC_URL"))
	if publicURLRaw != "" {
		canonical, err := normalizePublicURL(publicURLRaw)
		if err != nil {
			problems = append(problems, err)
		} else {
			cfg.PublicURL = canonical
		}
	}

	if cfg.OIDCClientID != "" {
		if cfg.OIDCIssuer == "" {
			problems = append(problems, errors.New("RELAY_OIDC_ISSUER is required when RELAY_OIDC_CLIENT_ID is set"))
		}
		if publicURLRaw == "" {
			problems = append(problems, errors.New("RELAY_PUBLIC_URL is required when RELAY_OIDC_CLIENT_ID is set"))
		}
	}
	if cfg.OIDCClientSecret != "" && cfg.OIDCClientID == "" {
		problems = append(problems, errors.New("RELAY_OIDC_CLIENT_SECRET requires RELAY_OIDC_CLIENT_ID"))
	}

	rawAuthMethods := getenv("RELAY_AUTH_METHODS")
	authMethods, authMethodProblems := parseAuthMethods(rawAuthMethods)
	cfg.AllowedAuthMethods = authMethods
	problems = append(problems, authMethodProblems...)
	if len(authMethodProblems) == 0 && len(authMethods) > 0 &&
		cfg.OIDCClientID != "" && !cfg.AllowsAuthMethod(auth.AuthMethodSession) {
		problems = append(problems, errors.New("RELAY_AUTH_METHODS must include \"session\" when RELAY_OIDC_CLIENT_ID is set"))
	}

	proxySecretRaw := getenv("RELAY_TRUSTED_PROXY_SECRET")
	if proxySecretRaw != "" {
		if strings.TrimSpace(proxySecretRaw) == "" {
			problems = append(problems, errors.New("RELAY_TRUSTED_PROXY_SECRET must not be whitespace-only"))
		} else {
			cfg.TrustedProxySecret = strings.TrimSpace(proxySecretRaw)
		}
	}

	proxyCIDRRaw := strings.TrimSpace(getenv("RELAY_TRUSTED_PROXY_CIDRS"))
	prefixes, proxyProblems := parseTrustedProxyCIDRs(proxyCIDRRaw)
	cfg.TrustedProxyCIDRs = prefixes
	problems = append(problems, proxyProblems...)

	proxyLogoutRaw := getenv("RELAY_PROXY_LOGOUT_URL")
	if proxyLogoutRaw != "" {
		trimmed := strings.TrimSpace(proxyLogoutRaw)
		if trimmed == "" {
			problems = append(problems, errors.New("RELAY_PROXY_LOGOUT_URL must not be whitespace-only"))
		} else if canonical, err := normalizeProxyLogoutURL(trimmed); err != nil {
			problems = append(problems, err)
		} else {
			cfg.ProxyLogoutURL = canonical
		}
	}

	if cfg.TrustedProxySecret != "" && proxyCIDRRaw == "" {
		problems = append(problems, errors.New("RELAY_TRUSTED_PROXY_SECRET requires RELAY_TRUSTED_PROXY_CIDRS"))
	}

	if cfg.InternalSecret == "" && cfg.AuthEnabled() {
		problems = append(problems, errors.New("RELAY_INTERNAL_SECRET is required when authentication is enabled"))
	}

	if raw := getenv("RELAY_EXECUTOR_DEADLINE"); raw != "" {
		d, err := time.ParseDuration(raw)
		switch {
		case err != nil:
			problems = append(problems,
				fmt.Errorf("RELAY_EXECUTOR_DEADLINE: %w", err))
		case d <= 0:
			problems = append(problems,
				errors.New("RELAY_EXECUTOR_DEADLINE must be positive"))
		default:
			cfg.ExecutorDeadline = d
		}
	}

	if raw := getenv("RELAY_LOG_LEVEL"); raw != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(strings.ToUpper(raw))); err != nil {
			problems = append(problems, fmt.Errorf("RELAY_LOG_LEVEL: %w", err))
		}
	}

	if len(problems) > 0 {
		return nil, errors.Join(problems...)
	}
	return cfg, nil
}

func normalizePublicURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("RELAY_PUBLIC_URL: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", errors.New("RELAY_PUBLIC_URL must use http or https")
	}
	if u.Host == "" {
		return "", errors.New("RELAY_PUBLIC_URL must include a host")
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") {
		return "", errors.New("RELAY_PUBLIC_URL must not include a query or fragment")
	}
	u.Scheme = scheme
	u.Host = auth.CanonicalURLHost(u)
	return strings.TrimRight(u.String(), "/"), nil
}

func normalizeProxyLogoutURL(raw string) (string, error) {
	if strings.ContainsAny(raw, "\r\n") {
		return "", errors.New("RELAY_PROXY_LOGOUT_URL is malformed")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("RELAY_PROXY_LOGOUT_URL: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", errors.New("RELAY_PROXY_LOGOUT_URL must use http or https")
	}
	if u.Host == "" || u.Hostname() == "" {
		return "", errors.New("RELAY_PROXY_LOGOUT_URL must include a host")
	}
	if u.User != nil {
		return "", errors.New("RELAY_PROXY_LOGOUT_URL must not include userinfo")
	}
	u.Scheme = scheme
	return u.String(), nil
}

var validAuthMethods = map[string]auth.AuthMethod{
	string(auth.AuthMethodBearer):  auth.AuthMethodBearer,
	string(auth.AuthMethodAPIKey):  auth.AuthMethodAPIKey,
	string(auth.AuthMethodProxy):   auth.AuthMethodProxy,
	string(auth.AuthMethodSession): auth.AuthMethodSession,
}

func parseAuthMethods(raw string) ([]auth.AuthMethod, []error) {
	if raw == "" {
		return nil, nil
	}
	if strings.TrimSpace(raw) == "" {
		return nil, []error{errors.New("RELAY_AUTH_METHODS must not be whitespace-only")}
	}
	var methods []auth.AuthMethod
	seen := make(map[auth.AuthMethod]struct{})
	var problems []error
	for _, part := range strings.Split(raw, ",") {
		entry := strings.TrimSpace(part)
		if entry == "" {
			problems = append(problems, fmt.Errorf("RELAY_AUTH_METHODS contains an empty entry %q", entry))
			continue
		}
		method, ok := validAuthMethods[entry]
		if !ok {
			problems = append(problems, fmt.Errorf("RELAY_AUTH_METHODS: unknown method %q", entry))
			continue
		}
		if _, dup := seen[method]; dup {
			problems = append(problems, fmt.Errorf("RELAY_AUTH_METHODS: duplicate method %q", entry))
			continue
		}
		seen[method] = struct{}{}
		methods = append(methods, method)
	}
	return methods, problems
}

func parseTrustedProxyCIDRs(raw string) ([]netip.Prefix, []error) {
	if raw == "" {
		return nil, nil
	}
	var prefixes []netip.Prefix
	var problems []error
	for _, part := range strings.Split(raw, ",") {
		entry := strings.TrimSpace(part)
		if entry == "" {
			problems = append(problems, errors.New("RELAY_TRUSTED_PROXY_CIDRS contains an empty entry"))
			continue
		}
		if strings.Contains(entry, "/") {
			prefix, err := parseTrustedProxyPrefix(entry)
			if err != nil {
				problems = append(problems, err)
				continue
			}
			prefixes = append(prefixes, prefix)
			continue
		}
		addr, err := netip.ParseAddr(entry)
		if err != nil || addr.Zone() != "" {
			problems = append(problems, fmt.Errorf("RELAY_TRUSTED_PROXY_CIDRS: invalid IP address %q", entry))
			continue
		}
		addr = addr.Unmap()
		prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return prefixes, problems
}

func parseTrustedProxyPrefix(entry string) (netip.Prefix, error) {
	prefix, err := netip.ParsePrefix(entry)
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("RELAY_TRUSTED_PROXY_CIDRS: invalid CIDR %q: %w", entry, err)
	}
	if prefix.Addr().Is4In6() {
		if prefix.Bits() < 96 {
			return netip.Prefix{}, fmt.Errorf("RELAY_TRUSTED_PROXY_CIDRS: IPv4-mapped IPv6 CIDR %q must have prefix length at least /96", entry)
		}
		addr := prefix.Addr().Unmap()
		return netip.PrefixFrom(addr, prefix.Bits()-96).Masked(), nil
	}
	return prefix.Masked(), nil
}

func or(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
