package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
)

const (
	// HeaderProxySecret carries the optional shared secret from a trusted
	// reverse proxy.
	HeaderProxySecret = "X-Relay-Proxy-Secret"

	// HeaderProxyUser carries the authenticated stable subject.
	HeaderProxyUser = "X-Auth-Request-User"

	// HeaderProxyEmail carries the authenticated user's email address.
	HeaderProxyEmail = "X-Auth-Request-Email"

	// HeaderProxyPreferredUsername carries the authenticated user's preferred
	// username.
	HeaderProxyPreferredUsername = "X-Auth-Request-Preferred-Username"
)

var (
	ErrProxyUntrusted = errors.New("request did not come from a trusted proxy")
	ErrProxySecret    = errors.New("invalid proxy secret")
	ErrProxySubject   = errors.New("missing proxy subject")
	ErrProxyUsername  = errors.New("proxy identity cannot produce a valid username")
)

var validUsernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,64}$`)

// ValidUsername reports whether value satisfies the user table username
// constraint.
func ValidUsername(value string) bool {
	return validUsernamePattern.MatchString(value)
}

// ProxyAuthenticator validates forwarded identity headers from a trusted
// reverse proxy.
type ProxyAuthenticator struct {
	prefixes []netip.Prefix
	secret   string
}

// NewProxyAuthenticator constructs a proxy authenticator for the given
// trusted prefixes and optional shared secret.
func NewProxyAuthenticator(prefixes []netip.Prefix, secret string) *ProxyAuthenticator {
	return &ProxyAuthenticator{
		prefixes: append([]netip.Prefix(nil), prefixes...),
		secret:   secret,
	}
}

// Enabled reports whether proxy authentication is configured.
func (a *ProxyAuthenticator) Enabled() bool {
	return a != nil && len(a.prefixes) > 0
}

// TrustedRemote reports whether remoteAddr falls within a configured trusted
// proxy prefix. It never consults forwarding headers.
func (a *ProxyAuthenticator) TrustedRemote(remoteAddr string) bool {
	if !a.Enabled() {
		return false
	}
	addr := remoteAddrIP(remoteAddr)
	if !addr.IsValid() {
		return false
	}
	for _, prefix := range a.prefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// Authenticate validates the trusted source, optional shared secret, and
// identity headers, returning claims suitable for provisioning. Proxy-forwarded
// email is treated as verified because the gateway is the identity authority.
func (a *ProxyAuthenticator) Authenticate(r *http.Request) (*Claims, error) {
	if !a.TrustedRemote(r.RemoteAddr) {
		return nil, ErrProxyUntrusted
	}
	if !a.checkSecret(r) {
		return nil, ErrProxySecret
	}

	subject := strings.TrimSpace(r.Header.Get(HeaderProxyUser))
	if subject == "" {
		return nil, ErrProxySubject
	}
	email := strings.TrimSpace(r.Header.Get(HeaderProxyEmail))
	preferred := strings.TrimSpace(r.Header.Get(HeaderProxyPreferredUsername))

	if preferred != "" && !ValidUsername(preferred) {
		return nil, ErrProxyUsername
	}

	verified := email != ""
	return &Claims{
		Subject:           subject,
		Email:             email,
		EmailVerified:     &verified,
		PreferredUsername: preferred,
	}, nil
}

func (a *ProxyAuthenticator) checkSecret(r *http.Request) bool {
	if a == nil || a.secret == "" {
		return true
	}
	got := sha256.Sum256([]byte(r.Header.Get(HeaderProxySecret)))
	want := sha256.Sum256([]byte(a.secret))
	return subtle.ConstantTimeCompare(got[:], want[:]) == 1
}

func remoteAddrIP(remoteAddr string) netip.Addr {
	host := remoteAddr
	if h, _, err := net.SplitHostPort(remoteAddr); err == nil {
		host = h
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	return addr.WithZone("").Unmap()
}
