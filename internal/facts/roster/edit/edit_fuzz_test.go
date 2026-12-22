package edit

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	tomledit "github.com/npikall/toml-edit"
	"github.com/pelletier/go-toml/v2/unstable"
)

// Whatever file it is handed, an edit never panics, an unedited document
// gives its bytes back, and an edit changes the span it names and no byte
// outside it: a removal takes the comments and blank lines above what it
// removes, and nothing else. The names come from the file, so an edit finds
// something to do. The seeds run in every `go test`.
//
// What it costs when this fails: team, adopt, remove or rename loses a
// comment or a line of the roster a person wrote.
func FuzzEdit(f *testing.F) {
	for _, src := range []string{
		editRoster, goldenRoster, strings.ReplaceAll(goldenRoster, "\n", "\r\n"),
		"cap = [ # why\n 1, # one\n]\nteams.a.share = 1\n[teams.b]\n# in b\n[teams.b.x]\n# in x\ny = 1\n# after b\n[agents]\n# the last\nz = {}",
	} {
		for op := range uint8(7) {
			f.Add([]byte(src), op, uint8(0))
			f.Add([]byte(src), op, uint8(1))
		}
	}
	f.Fuzz(func(t *testing.T, src []byte, op, n uint8) {
		d, err := tomledit.Parse(string(src))
		if err != nil {
			return
		}
		if d.String() != string(src) {
			t.Fatalf("unedited, the document is %q, not %q", d.String(), src)
		}
		agent, team := pick(children(src, agentsTable), n), pick(children(src, teamsTable), n)
		var got []byte
		switch op % 7 {
		case 0:
			got, err = SetEntry(src, agent, map[string]string{"team": "a \"b\" # c", "dir": "/w"})
			outside(t, src, got, err, agentsTable, agent)
		case 1:
			got, err = SetEntry(src, agent, nil, "kind", "team")
			outside(t, src, got, err, agentsTable, agent)
		case 2:
			got, err = SetTop(src, "cap", "3")
			outside(t, src, got, err, "cap")
		case 3:
			got, err = RemoveEntry(src, agent)
			removed(t, src, got, err, agentsTable, agent)
		case 4:
			got, err = RemoveTeam(src, team)
			removed(t, src, got, err, teamsTable, team)
		case 5:
			got, err = AddTeam(src, "new-team", 0.5, "hub")
			comments(t, src, got, err)
		case 6:
			got, err = RenameAgent(src, agent, "new-name")
			comments(t, src, got, err)
		}
	})
}

// pick is one of names, "hub" where there is none.
func pick(names []string, n uint8) string {
	if len(names) == 0 {
		return "hub"
	}
	return names[int(n)%len(names)]
}

// A span is one expression of a file, a header or a key and its value: the
// whole path it sets, its bytes from its first to the end of its line, and
// where the expression before it ended.
type span struct {
	path              []string
	after, start, end int
	inline            bool // the value is an inline table
}

// spans are src's expressions, in order.
func spans(src []byte) []span {
	var p unstable.Parser
	p.Reset(src)
	var out []span
	var table []string
	after := 0
	for p.NextExpression() {
		e := p.Expression()
		s := span{path: keyNames(e), after: after}
		raw := e.Raw
		if e.Kind == unstable.KeyValue {
			s.path = slices.Concat(table, s.path)
			s.inline = e.Value().Kind == unstable.InlineTable
		} else {
			table = s.path
			it := e.Key()
			it.Next()
			raw = it.Node().Raw
		}
		s.start, s.end = int(raw.Offset), int(raw.Offset+raw.Length)
		if e.Kind != unstable.KeyValue { // from the key back to its brackets
			s.start = bytes.LastIndexByte(src[:s.start], '[')
		}
		if i := bytes.IndexByte(src[s.end:], '\n'); i >= 0 {
			s.end += i + 1
		} else {
			s.end = len(src)
		}
		after = s.end
		out = append(out, s)
	}
	return out
}

func under(path, top []string) bool {
	return len(path) >= len(top) && slices.Equal(path[:len(top)], top)
}

// outside fails unless got is src with only path's own lines changed.
func outside(t *testing.T, src, got []byte, err error, path ...string) {
	t.Helper()
	if err != nil {
		return
	}
	for _, s := range spans(src) {
		if slices.Equal(s.path, path) {
			if len(got) < s.start+len(src)-s.end || !bytes.HasPrefix(got, src[:s.start]) || !bytes.HasSuffix(got, src[s.end:]) {
				t.Fatalf("setting %v changed a byte outside it:\n%q\nbefore:\n%q", path, got, src)
			}
			return
		}
	}
	t.Fatalf("%v was set, and the file has no such line:\n%q", path, src)
}

// removed fails unless got is src without path's lines and the comments and
// blank lines above each.
func removed(t *testing.T, src, got []byte, err error, path ...string) {
	t.Helper()
	if err != nil {
		return
	}
	var want []byte
	at := 0
	for _, s := range spans(src) {
		if s.inline && len(s.path) < len(path) && under(path, s.path) {
			return // inside an inline table, with no line of its own
		}
		if under(s.path, path) {
			want = append(want, src[at:s.after]...)
			at = s.end
		}
	}
	if want = append(want, src[at:]...); !bytes.Equal(got, want) {
		t.Fatalf("removing %v gave:\n%q\nwant:\n%q\nbefore:\n%q", path, got, want, src)
	}
}

// comments fails unless each line of src that starts with # is in got as
// many times.
func comments(t *testing.T, src, got []byte, err error) {
	t.Helper()
	if err != nil {
		return
	}
	count := func(b []byte) map[string]int {
		m := map[string]int{}
		for l := range strings.SplitSeq(string(b), "\n") {
			if l = strings.TrimSpace(l); strings.HasPrefix(l, "#") {
				m[l]++
			}
		}
		return m
	}
	after := count(got)
	for l, n := range count(src) {
		if after[l] < n {
			t.Fatalf("the comment %q is lost:\n%q\nbefore:\n%q", l, got, src)
		}
	}
}
