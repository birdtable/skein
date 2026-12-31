package refused_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/facts/refused"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

func TestMain(m *testing.M) {
	code, err := testkit.Main(m)
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// A refused write is named with its database and reason, for a day, to the
// databases it is of.
//
// What it costs when this fails: a write is lost and nobody is told.
func TestARefusedWriteIsNamedForADay(t *testing.T) {
	t.Parallel()
	state, now := isolate.TempDir(t), time.Now()
	for _, name := range []string{"BindSession", "PutNotice"} {
		if err := refused.Keep(t.Context(), state, refused.Write{Database: "acme", Name: name, Why: "not this one", At: now}); err != nil {
			t.Fatal(err)
		}
	}
	said, err := refused.Said(state, now, "acme", "machine")
	if err != nil || !strings.HasPrefix(said, "2 writes were refused") || !strings.Contains(said, "PutNotice to the acme database: not this one") {
		t.Errorf("said %q, %v", said, err)
	}
	if said, err = refused.Said(state, now, "tidy"); err != nil || said != "" {
		t.Errorf("another database's: %q, %v", said, err)
	}
	if said, err = refused.Said(state, now.Add(25*time.Hour)); err != nil || said != "" {
		t.Errorf("a day later: %q, %v", said, err)
	}
}
