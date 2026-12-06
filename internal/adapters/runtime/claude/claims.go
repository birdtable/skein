package claude

import (
	"path/filepath"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.Claimer = (*Claude)(nil)

// Claim is, for spec.Claimer, the session id and the name a claude command line opens: the
// value of --resume (or -r) or --session-id, in either form, and of --name.
// A resume by transcript path is that transcript's id. A value that is no
// session id, a resume by search words, is none. The words after -- are the
// prompt, and are not read; nothing else of the line is kept.
func (*Claude) Claim(argv []string) (id, name string) {
	for i := 1; i < len(argv); i++ {
		a := argv[i]
		if a == "--" {
			break
		}
		flag, val, eq := strings.Cut(a, "=")
		if !eq && i+1 < len(argv) && !strings.HasPrefix(argv[i+1], "-") {
			val = argv[i+1]
		}
		switch flag {
		case flagResume, "-r", flagSessionID:
			if v := strings.TrimSuffix(filepath.Base(val), ".jsonl"); IsSessionID(v) {
				id = v
			}
		case "--name":
			name = val
		}
	}
	return id, name
}
