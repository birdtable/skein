package inbox

import "testing"

// A note a person or an agent sent only informs: it asks nothing the
// session must stop for. A note skein wrote itself keeps its old standing, a
// blocker, until a sender's word says otherwise.
//
// What it costs when this fails: every message between seats reaches the
// session as a blocking error again, and a seat cannot tell news from a stop.
func TestANoteFromASenderInformsAndSkeinsOwnDoesNot(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		id   string
		want bool
	}{
		{"send-1a2b3c4d", true},
		{"msg-1a2b3c4d", true},
		{"standdown-9f3a", false}, // a stand-down request is a blocker
		{"watch-1", false},
		{"q", false},
	} {
		if got := (Note{ID: c.id}).Informs(); got != c.want {
			t.Errorf("note %s informs %v, want %v", c.id, got, c.want)
		}
	}
	notes := []Note{{ID: "send-1"}, {ID: "msg-2"}}
	if !AllInform(notes) || AllInform(append(notes, Note{ID: "watch-1"})) || AllInform(nil) {
		t.Errorf("AllInform over %+v", notes)
	}
}
