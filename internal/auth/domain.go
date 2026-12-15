package auth

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// NormalizeDomain trims and lowercases a domain claim and validates that it is
// a bare domain name. CLI commands, manifests, and the API share this rule.
func NormalizeDomain(raw string) (string, error) {
	domain := strings.ToLower(strings.TrimSpace(raw))
	if domain == "" {
		return "", errors.New("domain is required")
	}
	if strings.IndexFunc(domain, unicode.IsSpace) >= 0 {
		return "", fmt.Errorf("invalid domain %q: must not contain whitespace", raw)
	}
	if strings.Contains(domain, ":") {
		return "", fmt.Errorf("invalid domain %q: must not include a scheme", raw)
	}
	if strings.ContainsAny(domain, "/\\") {
		return "", fmt.Errorf("invalid domain %q: must not include a path", raw)
	}
	if strings.Contains(domain, "@") {
		return "", fmt.Errorf("invalid domain %q: must not include '@'", raw)
	}
	if !strings.Contains(domain, ".") {
		return "", fmt.Errorf("invalid domain %q: must contain a dot", raw)
	}
	return domain, nil
}
