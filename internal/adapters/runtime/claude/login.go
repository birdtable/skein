package claude

// Whether Claude is signed in to
// a config home, read from the account its .claude.json names. Presence
// only: the account's fields and any key are never kept or printed,
// and skein signs nobody in.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"

	"github.com/birdtable/go-files/nowait"

	"github.com/birdtable/skein/internal/kernel/access"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Check is the word Claude's findings lead with.
const Check = "claude"

// Login is whether Claude is signed in to h: Yes where its .claude.json
// names an account or a key, No where it names none or there is none yet,
// Unread where it can't be read. A home is named by its label, never its
// folder.
func Login(h Home) access.Access {
	a := access.Access{Check: Check, Of: "home " + h.Label, Where: fmt.Sprintf("home %s's own sign-in, which Claude writes to its .claude.json", h.Label)}
	path, err := GlobalFile(h)
	if err != nil {
		a.Detail = err.Error()
		return a
	}
	b, err := readNoWait(path, MaxGlobal)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		a.Got, a.Detail = spec.No, "Claude has not been signed in here: it has no .claude.json yet"
	case errors.Is(err, nowait.ErrOverCap):
		a.Detail = fmt.Sprintf("its .claude.json holds more than the %d bytes this reader takes", MaxGlobal)
	case err != nil:
		a.Detail = "its .claude.json could not be read"
	default:
		a.Got, a.Detail = ParseLogin(b)
	}
	return a
}

// LoginAt is Login of the home labelled label at dir, the default one
// where def: the reading a caller that does not name the runtime takes.
func LoginAt(label, dir string, def bool) access.Access {
	return Login(Home{Label: label, Dir: dir, Default: def})
}

// ParseLogin is Login over a .claude.json's bytes, and why where it is not
// Yes. Only whether each key holds something is read.
func ParseLogin(b []byte) (spec.Tri, string) {
	var g map[string]any
	if err := json.Unmarshal(b, &g); err != nil {
		return spec.Unread, "its .claude.json is not the JSON Claude writes"
	}
	for _, k := range []string{"oauthAccount", "primaryApiKey"} {
		switch v := g[k].(type) {
		case string:
			if v != "" {
				return spec.Yes, ""
			}
		case map[string]any:
			if len(v) > 0 {
				return spec.Yes, ""
			}
		}
	}
	return spec.No, "its .claude.json names no signed-in account"
}
