package redact

import (
	"crypto/sha256"
	"encoding/hex"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
)

// Target is an edge's target as the record keeps it (7.8, R6, decision
// 10): a URL is its host, so its path, its query and a token in either
// never reach the record; a host or an address is itself, without its
// port; anything else, a path above all, is "sha256:" and the digest of
// the whole, so a person's home folder is never written. "" is "".
func Target(s string) string {
	s = strings.TrimSpace(s)
	switch {
	case s == "":
		return ""
	case strings.Contains(s, "://"):
		u, err := url.Parse(s)
		if err != nil || u.Hostname() == "" {
			return digest(s) // a file: URL, or one that does not parse, is its digest
		}
		return strings.ToLower(u.Hostname())
	}
	if a, err := netip.ParseAddr(s); err == nil {
		return a.String()
	}
	// a host, with a port or not, read as a URL's authority: one with a
	// path, a user, a query or a fragment is no host
	u, err := url.Parse("//" + s)
	if err == nil && u.Path == "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && isHost(u.Hostname()) {
		return strings.ToLower(u.Hostname())
	}
	return digest(s)
}

// hostname is a DNS name's shape: letters, digits, dots and hyphens.
var hostname = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9.-]*[A-Za-z0-9])?$`)

// isHost is whether s is an IP address or a host's name. The hook imports
// redact, and imports no net (TestTheHookImportsNoNetwork): netip reads
// an address without it.
func isHost(s string) bool {
	_, err := netip.ParseAddr(s)
	return err == nil || hostname.MatchString(s)
}

// digest is "sha256:" and s's SHA-256 in hex.
func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return "sha256:" + hex.EncodeToString(sum[:])
}
