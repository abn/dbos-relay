package auth_test

import (
	"errors"
	"net/http"
	"net/netip"
	"testing"

	"github.com/abn/relay/internal/auth"
)

func TestProxyAuthenticatorTrustBoundary(t *testing.T) {
	authenticator := auth.NewProxyAuthenticator([]netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
	}, "")

	req := httptestRequest("GET", "10.1.2.3:9000")
	req.Header.Set(auth.HeaderProxyUser, "auth0|alice")
	claims, err := authenticator.Authenticate(req)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if claims.Subject != "auth0|alice" {
		t.Fatalf("claims = %+v, want subject auth0|alice", claims)
	}
	if claims.PreferredUsername != "" {
		t.Fatalf("PreferredUsername = %q, want empty when header is omitted", claims.PreferredUsername)
	}
	if claims.EmailVerified == nil || *claims.EmailVerified {
		t.Fatalf("EmailVerified = %v, want false when no email is forwarded", claims.EmailVerified)
	}

	untrusted := httptestRequest("GET", "203.0.113.5:9000")
	untrusted.Header.Set("X-Forwarded-For", "10.1.2.3")
	untrusted.Header.Set(auth.HeaderProxyUser, "alice")
	if _, err := authenticator.Authenticate(untrusted); !errors.Is(err, auth.ErrProxyUntrusted) {
		t.Fatalf("Authenticate untrusted error = %v, want ErrProxyUntrusted", err)
	}
}

func TestProxyAuthenticatorSecretAndHeaders(t *testing.T) {
	authenticator := auth.NewProxyAuthenticator([]netip.Prefix{
		netip.MustParsePrefix("127.0.0.1/32"),
	}, "shared-secret")

	req := httptestRequest("GET", "127.0.0.1:9000")
	req.Header.Set(auth.HeaderProxyUser, " bob ")
	req.Header.Set(auth.HeaderProxyEmail, " bob@example.org ")
	req.Header.Set(auth.HeaderProxyPreferredUsername, " bob.smith ")
	if _, err := authenticator.Authenticate(req); !errors.Is(err, auth.ErrProxySecret) {
		t.Fatalf("missing secret error = %v, want ErrProxySecret", err)
	}

	req.Header.Set(auth.HeaderProxySecret, "wrong")
	if _, err := authenticator.Authenticate(req); !errors.Is(err, auth.ErrProxySecret) {
		t.Fatalf("wrong secret error = %v, want ErrProxySecret", err)
	}

	req.Header.Set(auth.HeaderProxySecret, "shared-secret")
	claims, err := authenticator.Authenticate(req)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if claims.Subject != "bob" || claims.Email != "bob@example.org" || claims.PreferredUsername != "bob.smith" {
		t.Fatalf("claims = %+v, want trimmed proxy identity", claims)
	}
	if claims.EmailVerified == nil || !*claims.EmailVerified {
		t.Fatal("EmailVerified = false, want true when proxy forwards an email")
	}

	req.Header.Del(auth.HeaderProxyUser)
	if _, err := authenticator.Authenticate(req); !errors.Is(err, auth.ErrProxySubject) {
		t.Fatalf("missing subject error = %v, want ErrProxySubject", err)
	}

	req.Header.Set(auth.HeaderProxyUser, "bob")
	req.Header.Set(auth.HeaderProxyPreferredUsername, "invalid user")
	if _, err := authenticator.Authenticate(req); !errors.Is(err, auth.ErrProxyUsername) {
		t.Fatalf("invalid username error = %v, want ErrProxyUsername", err)
	}
}

func TestProxyAuthenticatorZonedRemoteAddress(t *testing.T) {
	authenticator := auth.NewProxyAuthenticator([]netip.Prefix{
		netip.MustParsePrefix("fe80::/64"),
	}, "")
	req := httptestRequest("GET", "[fe80::1%eth0]:9000")
	req.Header.Set(auth.HeaderProxyUser, "alice")
	claims, err := authenticator.Authenticate(req)
	if err != nil {
		t.Fatalf("Authenticate zoned remote address: %v", err)
	}
	if claims.Subject != "alice" {
		t.Fatalf("Subject = %q, want alice", claims.Subject)
	}
}

func httptestRequest(method, remoteAddr string) *http.Request {
	req, err := http.NewRequest(method, "/v2/users/me", nil)
	if err != nil {
		panic(err)
	}
	req.RemoteAddr = remoteAddr
	return req
}
