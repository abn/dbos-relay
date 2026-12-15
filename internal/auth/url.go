package auth

import (
	"net/url"
	"strings"
)

// CanonicalURLHost returns the lowercased URL host with the default port for
// its http or https scheme removed. IPv6 literals keep their brackets.
func CanonicalURLHost(u *url.URL) string {
	if u == nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	hostname := strings.ToLower(u.Hostname())
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if strings.Contains(hostname, ":") {
		hostname = "[" + hostname + "]"
	}
	if port != "" {
		return hostname + ":" + port
	}
	return hostname
}
