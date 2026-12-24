package ending

import (
	"testing"

	"github.com/birdtable/go-run/exit"
)

// skein's endings are a table exit.New takes, and each kind ends on its own
// word and code: done and its two neighbours 0, then failed to declined 1
// to 6.
//
// What it costs when this fails: a command's ending is the zero Ending, code
// 1 whatever it meant, or a script that branches on 3 for busy reads another
// kind's code.
func TestSkeinsEndingsAreOneTable(t *testing.T) {
	t.Parallel()
	if _, err := exit.New(Kinds()...); err != nil {
		t.Fatalf("exit.New refuses skein's endings: %v", err)
	}
	want := map[string]int{
		Done: 0, NeedsYou: 0, StoppedAt: 0,
		Failed: 1, Usage: 2, Busy: 3, NotReady: 4, Refused: 5, Declined: 6,
	}
	if n := len(Table().Kinds()); n != len(want) {
		t.Fatalf("the table has %d kinds, want %d", n, len(want))
	}
	for kind, code := range want {
		e := Table().End(kind, "", "")
		if e.Word() != kind || e.Code() != code || Code(kind) != code {
			t.Errorf("%s ends on %q, code %d (Code %d); want %q, code %d", kind, e.Word(), e.Code(), Code(kind), kind, code)
		}
	}
}

// As keeps a printing's 0 and gives a failure its kind's code.
//
// What it costs when this fails: a refusal skein printed exits 0, or a done
// exits as the kind it would have been.
func TestAsGivesAFailureItsKindsCode(t *testing.T) {
	t.Parallel()
	if got := As(Refused, 0); got != 0 {
		t.Errorf("As(refused, 0) = %d, want 0", got)
	}
	if got := As(Refused, 1); got != 5 {
		t.Errorf("As(refused, 1) = %d, want 5", got)
	}
}

// A code read back is its kind, and every kind has a meaning the doc prints
// and a place on the help's one line.
//
// What it costs when this fails: a plan action's refused code ends as done,
// or docs/exit-codes.md has a row with no meaning.
func TestACodeReadsBackAsItsKind(t *testing.T) {
	t.Parallel()
	for code, kind := range map[int]string{0: Done, 1: Failed, 2: Usage, 3: Busy, 4: NotReady, 5: Refused, 6: Declined, 7: ""} {
		if got := KindOf(code); got != kind {
			t.Errorf("KindOf(%d) = %q, want %q", code, got, kind)
		}
	}
	if got := As(KindOf(Code(Refused)), 1); got != Code(Refused) {
		t.Errorf("a refused action's code read back ends %d, want %d", got, Code(Refused))
	}
	for _, k := range Kinds() {
		if Meaning(k.Name) == "" {
			t.Errorf("%s has no meaning", k.Name)
		}
	}
	if got, want := Summary(), "0 done (queued too: it starts by itself) ·\n1 failed, or a reading not taken · 2 usage · 3 busy · 4 not ready, the\nEngine among it · 5 refused, nothing touched"; got != want {
		t.Errorf("Summary() = %q, want %q", got, want)
	}
}
