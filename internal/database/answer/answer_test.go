package answer

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// TestMain keeps the run's environment out of the tests.
func TestMain(m *testing.M) {
	code, err := testkit.Main(m)
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// A fake is a database of a few messages, and of Close, which is none. It
// keeps the names of the methods that were called.
type fake struct{ called []string }

func (f *fake) Close() error {
	f.called = append(f.called, "Close")
	return nil
}

func (f *fake) Binding(_ context.Context, project, agent string) (spec.Binding, error) {
	f.called = append(f.called, "Binding")
	if agent != "builder-2" {
		return spec.Binding{}, spec.ErrNoBinding
	}
	return spec.Binding{Project: project, Agent: agent, SessionID: "s1"}, nil
}

func (f *fake) LedgerLines(_ context.Context, project string, to io.Writer) error {
	f.called = append(f.called, "LedgerLines")
	_, err := io.WriteString(to, "the lines of "+project)
	return err
}

func (f *fake) FleetList() spec.FleetList { return fleets{f: f} }

type fleets struct {
	spec.FleetList
	f *fake
}

func (l fleets) Read(context.Context) ([]spec.Fleet, error) {
	l.f.called = append(l.f.called, "FleetList.Read")
	return []spec.Fleet{{Name: "acme"}}, nil
}

func message(t *testing.T, name string, args ...any) spec.DatabaseMessage {
	t.Helper()
	m := spec.DatabaseMessage{Version: spec.DatabaseMessagesVersion, Name: name}
	for _, a := range args {
		raw, err := spec.WriteDatabaseValue(a)
		if err != nil {
			t.Fatal(err)
		}
		m.Args = append(m.Args, raw)
	}
	return m
}

// result is a's one result, read as a T.
func result[T any](t *testing.T, a spec.DatabaseAnswer) T {
	t.Helper()
	var v T
	if a.Refused != nil || len(a.Results) != 1 {
		t.Fatalf("answered %d results, refused %v; want one result", len(a.Results), a.Refused)
	}
	if err := spec.ReadDatabaseValue(a.Results[0], &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// A known message calls the method it names, with its arguments in order,
// and the method's result comes back.
//
// What it costs when this fails: the Engine reads another agent's row, or
// none, from skein-database.
func TestAKnownMessageIsCalledAndAnswered(t *testing.T) {
	t.Parallel()
	db := &fake{}
	b := result[spec.Binding](t, Message(t.Context(), db, message(t, "Binding", "acme", "builder-2")))
	if b.Project != "acme" || b.Agent != "builder-2" || b.SessionID != "s1" {
		t.Errorf("Binding answered %+v", b)
	}
	if got := result[[]byte](t, Message(t.Context(), db, message(t, "LedgerLines", "acme"))); string(got) != "the lines of acme" {
		t.Errorf("LedgerLines wrote %q", got)
	}
	if got := result[[]spec.Fleet](t, Message(t.Context(), db, message(t, "FleetList"))); len(got) != 1 || got[0].Name != "acme" {
		t.Errorf("FleetList answered %+v", got)
	}
	if want := []string{"Binding", "LedgerLines", "FleetList.Read"}; !reflect.DeepEqual(db.called, want) {
		t.Errorf("called %v, want %v", db.called, want)
	}
}

// What can't be answered is refused in words, and no method is called.
//
// What it costs when this fails: a message reaches a method that is none of
// the messages, as Close, or calls one with arguments it was not given.
func TestAMessageThatCannotBeAnsweredCallsNothing(t *testing.T) {
	t.Parallel()
	unread := message(t, "Binding", "acme", "builder-2")
	unread.Args[1] = json.RawMessage(`7`)
	for _, c := range []struct {
		name string
		m    spec.DatabaseMessage
		want string
	}{
		{"a method that is no message", message(t, "Close"), `the database message "Close" is not known`},
		{"a message this database lacks", message(t, "Projects"), `this database does not answer "Projects"`},
		{"too few arguments", message(t, "Binding", "acme"), "Binding: too few arguments, 1"},
		{"too many arguments", message(t, "Binding", "acme", "builder-2", "more"), "Binding: too many arguments, 3"},
		{"an argument of another type", unread, "Binding: an argument can't be read"},
	} {
		db := &fake{}
		a := Message(t.Context(), db, c.m)
		if a.Refused == nil || !strings.Contains(a.Refused.Text, c.want) || len(a.Results) != 0 {
			t.Errorf("%s: answered %d results, refused %v; want %q", c.name, len(a.Results), a.Refused, c.want)
		}
		if len(db.called) != 0 {
			t.Errorf("%s: called %v", c.name, db.called)
		}
	}
	lacks := struct{}{}
	if a := Message(t.Context(), lacks, message(t, "FleetList")); a.Refused == nil {
		t.Error("FleetList of a database with no list of fleets was answered")
	}
}

// A method's own error comes back as the refusal, still the error it was.
//
// What it costs when this fails: an agent with no binding reads as a database
// that could not be read, or as one that has an empty binding.
func TestAMethodsErrorIsTheRefusal(t *testing.T) {
	t.Parallel()
	db := &fake{}
	a := Message(t.Context(), db, message(t, "Binding", "acme", "hub"))
	if a.Refused == nil || !errors.Is(a.Refused, spec.ErrNoBinding) || a.Refused.Text != spec.ErrNoBinding.Error() {
		t.Errorf("refused %v, want %v", a.Refused, spec.ErrNoBinding)
	}
	if want := []string{"Binding"}; !reflect.DeepEqual(db.called, want) {
		t.Errorf("called %v, want %v", db.called, want)
	}
}
