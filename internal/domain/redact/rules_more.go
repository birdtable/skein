package redact

import (
	"regexp"
	"slices"

	"github.com/birdtable/go-run/redact/shape"

	kredact "github.com/birdtable/skein/internal/kernel/redact"
)

// Shipped is the rules skein ships, in the order they run: shape's Common,
// the kernel's Own, then More. The kernel's own fallback (kredact.New) is
// Common and Own alone, for a build or a test that wired none; the binary
// wires New's.
func Shipped() []shape.Rule { return slices.Concat(shape.Common(), kredact.Own(), More()) }

// New is the shipped rules, checked: what the binary hands kredact.Use.
func New() (shape.Rules, error) { return shape.New(Shipped()...) }

// More is the shapes a tool's output can hold past the ones a fleet met
// first (#2666), each one row under gitleaks' id and pattern where gitleaks
// has one, so its fixture's ratchet compares the two; it lives here, not
// beside Own, since the kernel holds 200 lines. Each takes the whole
// token where gitleaks stops at its length, so no tail of one is left.
// Then two of skein's own, a person's secret in a shape gitleaks has no
// rule for outside a curl line or at all:
//   - bearer-token: an Authorization header's Bearer value of 16 or more
//     characters, the word Bearer kept;
//   - database-url-password: a URL's password of 8 or more characters,
//     after its user's colon and before the at sign that ends the user
//     part, and not a $ variable's reference, the scheme and the user kept
//     (.gitleaks.toml has the same rule, by its id).
func More() []shape.Rule {
	return []shape.Rule{
		{ID: "stripe-access-token", Pattern: regexp.MustCompile(`\b(?:sk|rk)_(?:test|live|prod)_[a-zA-Z0-9]{10,}`)},
		{ID: "npm-access-token", Pattern: regexp.MustCompile(`(?i)\bnpm_[a-z0-9]{36,}`)},
		{ID: "pypi-upload-token", Pattern: regexp.MustCompile(`pypi-AgEIcHlwaS5vcmc[\w-]{50,}`)},
		{ID: "gcp-api-key", Pattern: regexp.MustCompile(`\bAIza[\w-]{35,}`)},
		{ID: "azure-ad-client-secret", Pattern: regexp.MustCompile(`[a-zA-Z0-9_~.]{3}\dQ~[a-zA-Z0-9_~.-]{31,}`)},
		{ID: "bearer-token", Pattern: regexp.MustCompile(`(?i)\b(bearer\s+)[A-Za-z0-9._~+/=-]{16,}`), Keep: 1},
		{ID: "database-url-password", Pattern: regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://[^\s/:@]+:)[^\s/@$][^\s/@]{7,}@`), Keep: 1},
	}
}
