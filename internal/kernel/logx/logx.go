// Package logx is skein's structured log: JSON lines through log/slog,
// redacted before they are written. No message text, prompt or token ever
// reaches a line: a key that holds one is dropped whatever its value, and
// every other string passes through gitleaks' rules
// (internal/kernel/redact).
package logx

import (
	"io"
	"log/slog"
	"strings"

	"github.com/birdtable/skein/internal/kernel/redact"
)

// dropped are the keys whose values never reach a log, matched on the key
// in lower case: what a session said, and anything that signs someone in.
var dropped = []string{"text", "message", "prompt", "body", "content", "token", "secret", "password", "authorization", "cookie", "credential"}

// MaxValue is the longest string a log line keeps of one value.
const MaxValue = 512

// New is a logger writing JSON lines to w, redacted.
func New(w io.Writer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{ReplaceAttr: Redact}))
}

// Discard is a logger that writes nothing, for a caller given none.
func Discard() *slog.Logger { return slog.New(slog.DiscardHandler) }

// Redact is the ReplaceAttr every skein log runs: a dropped key's value is
// replaced, and every string is cut to MaxValue and redacted.
func Redact(_ []string, a slog.Attr) slog.Attr {
	key := strings.ToLower(a.Key)
	for _, d := range dropped {
		if strings.Contains(key, d) {
			return slog.String(a.Key, "[dropped]")
		}
	}
	if a.Value.Kind() == slog.KindString || a.Value.Kind() == slog.KindAny {
		s := a.Value.String()
		if len(s) > MaxValue {
			s = s[:MaxValue] + "…"
		}
		return slog.String(a.Key, redact.Shapes().String(s))
	}
	return a
}
