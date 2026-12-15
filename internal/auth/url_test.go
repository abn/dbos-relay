package auth_test

import (
	"net/url"
	"testing"

	"github.com/abn/relay/internal/auth"
)

func TestCanonicalURLHost(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{raw: "https://Relay.Example.ORG:443/path", want: "relay.example.org"},
		{raw: "http://Relay.Example.ORG:80/", want: "relay.example.org"},
		{raw: "https://relay.example.org:8443/", want: "relay.example.org:8443"},
		{raw: "http://relay.example.org:443/", want: "relay.example.org:443"},
		{raw: "https://[::1]:443/", want: "[::1]"},
		{raw: "https://[::1]:8443/", want: "[::1]:8443"},
	}
	for _, tc := range cases {
		u, err := url.Parse(tc.raw)
		if err != nil {
			t.Fatalf("url.Parse(%q): %v", tc.raw, err)
		}
		if got := auth.CanonicalURLHost(u); got != tc.want {
			t.Errorf("CanonicalURLHost(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
	if got := auth.CanonicalURLHost(nil); got != "" {
		t.Errorf("CanonicalURLHost(nil) = %q, want empty string", got)
	}
}
