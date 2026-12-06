package record

import (
	"regexp"
	"slices"
	"testing"
)

// transcript_register_v is registered over sessions and the sources of kind
// transcript, and each column it returns is a registered column of the
// table it is read from, under the name the view gives it; it returns no
// path.
//
// What it costs when this fails: the register lists a session read from a
// spool or a ledger as a transcript, names a column a rename left behind,
// or hands out the path, which can name a person.
func TestTranscriptRegisterView(t *testing.T) {
	t.Parallel()
	i := slices.IndexFunc(Views(), func(v View) bool { return v.Name == "transcript_register_v" })
	if i < 0 {
		t.Fatal("transcript_register_v is not registered")
	}
	v := Views()[i]
	if err := v.Check(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(v.Reads, []string{"sessions", "sources"}) {
		t.Errorf("Reads = %v, want sessions and sources", v.Reads)
	}
	if !regexp.MustCompile(`JOIN sources src ON src\.id = s\.source_id AND src\.kind = 'transcript'`).MatchString(v.SQL) {
		t.Errorf("the view does not join each session to its own source of kind transcript:\n%s", v.SQL)
	}
	alias := map[string]string{"s": "sessions", "src": "sources"}
	cols := map[string][]string{}
	for _, tb := range Tables() {
		for _, c := range tb.Columns {
			cols[tb.Name] = append(cols[tb.Name], c.Name)
		}
	}
	var got []string
	for _, m := range regexp.MustCompile(`(\w+)\.(\w+) AS (\w+)`).FindAllStringSubmatch(v.SQL, -1) {
		table, col, as := alias[m[1]], m[2], m[3]
		if !slices.Contains(cols[table], col) {
			t.Errorf("%s returns %s.%s, which %s does not hold", v.Name, m[1], col, table)
		}
		if col == "path" || col == "transcript_path" {
			t.Errorf("%s returns %s.%s, a path", v.Name, m[1], col)
		}
		got = append(got, as)
	}
	if !slices.Equal(got, v.Returns) {
		t.Errorf("the SQL returns %v, Returns says %v", got, v.Returns)
	}
}
