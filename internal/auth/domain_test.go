package auth_test

import (
	"testing"

	"github.com/abn/relay/internal/auth"
)

func TestNormalizeDomain(t *testing.T) {
	valid := []struct {
		raw  string
		want string
	}{
		{raw: "example.org", want: "example.org"},
		{raw: " Mixed.Example.ORG ", want: "mixed.example.org"},
	}
	for _, tc := range valid {
		got, err := auth.NormalizeDomain(tc.raw)
		if err != nil {
			t.Errorf("NormalizeDomain(%q) error: %v", tc.raw, err)
			continue
		}
		if got != tc.want {
			t.Errorf("NormalizeDomain(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	invalid := []string{
		"",
		"   ",
		"https://example.org",
		"example.org/path",
		`example.org\path`,
		"user@example.org",
		"example org",
		"localhost",
	}
	for _, raw := range invalid {
		if got, err := auth.NormalizeDomain(raw); err == nil {
			t.Errorf("NormalizeDomain(%q) = %q, want error", raw, got)
		}
	}
}
