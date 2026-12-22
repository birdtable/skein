package redact

// The secrets' shapes every caller takes out are go-run's redact/shape
// rules (A-28): built once by the binary (cmd/skein's main) and handed out
// here, the one package skein's layers reach them through. go-run's shape
// is a kernel module (internal/tooling/repo's kernelModules): a library over
// Go's regexp, which imports nothing but the standard library.

import (
	"regexp"
	"sync"
	"sync/atomic"

	"github.com/birdtable/go-run/redact/shape"
)

// Own are skein's rules beside shape's Common, appended to it, so nothing
// skein's own patterns took out before A-28 shows after it. First the token
// a session's http hook carries (facts/hooktoken), whole. Then the GitHub
// and Slack tokens Common's github-pat and slack-bot-token leave (a GitHub
// Action's token is ghs_), each under gitleaks' id and pattern for it. Then
// the old patterns' width where gitleaks' is narrower, each run after the
// narrow rules so a token of gitleaks' shape keeps gitleaks' id:
//   - slack-token: any xox[abposr]- token of 10 or more characters, which
//     takes xoxa-, xoxo-, xoxs-, xoxr- and a body not in digit groups;
//   - assigned-secret-value (the id of skein's own gitleaks rule, in
//     .gitleaks.toml): an api key, secret, token, password or auth set to
//     12 or more characters, its key= kept.
func Own() []shape.Rule {
	return []shape.Rule{
		{ID: "skein-hook-token", Pattern: regexp.MustCompile(`skeinhook_[A-Za-z0-9_-]+\.[A-Za-z0-9_-]{43}`)},
		{ID: "github-app-token", Pattern: regexp.MustCompile(`(?:ghu|ghs)_[0-9a-zA-Z]{36}`)},
		{ID: "github-oauth", Pattern: regexp.MustCompile(`gho_[0-9a-zA-Z]{36}`)},
		{ID: "github-refresh-token", Pattern: regexp.MustCompile(`ghr_[0-9a-zA-Z]{36}`)},
		{ID: "slack-user-token", Pattern: regexp.MustCompile(`xox[pe](?:-[0-9]{10,13}){3}-[a-zA-Z0-9-]{28,34}`)},
		{ID: "slack-token", Pattern: regexp.MustCompile(`\bxox[abposr]-[A-Za-z0-9-]{10,}\b`)},
		{ID: "assigned-secret-value", Pattern: regexp.MustCompile(`(?i)\b((?:api[_-]?key|secret|token|passw(?:or)?d|auth)\s*[:=]\s*)["']?[A-Za-z0-9_./+=-]{12,}["']?`), Keep: 1},
	}
}

// New is the rules skein takes out: shape's Common, then Own.
func New() (shape.Rules, error) { return shape.New(append(shape.Common(), Own()...)...) }

var (
	wired atomic.Pointer[shape.Rules] //nolint:gochecknoglobals // registry: the rules are wired once, for every caller
	// fallback is New's rules, for a build or a test that wired none:
	// redaction that falls back to nothing would let a secret through (R9).
	fallback = sync.OnceValue(func() shape.Rules { //nolint:gochecknoglobals // cache: New's rules, built once for a caller that wired none
		r, err := New()
		if err != nil {
			panic(err) // rules New refuses are a bug, which every test meets
		}
		return r
	})
)

// Use makes r the rules Shapes hands out. The binary calls it once, before
// any command runs.
func Use(r shape.Rules) { wired.Store(&r) }

// Shapes is the rules the wiring gave Use, or New's when it gave none.
func Shapes() shape.Rules {
	if r := wired.Load(); r != nil {
		return *r
	}
	return fallback()
}
