//go:build cgo

package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// wholeLine is a line with every member a command or a hook can set. The
// test fails on a field it leaves empty, so a new member is added here and
// shown to come back.
func wholeLine(t *testing.T) ledger.Line {
	t.Helper()
	exit := 2
	at := time.Date(2026, 12, 7, 9, 0, 0, 123456789, time.UTC)
	l := ledger.Line{
		Schema: ledger.Schema, At: at, Project: "acme", Agent: "builder-2", Action: ledger.Started, Reason: "asked for", By: "hub",
		Config: "c0ffee", Exit: &exit, Session: "s-1", Ticket: "acme/app#7", Minutes: 4, Fresh: true, PastLimit: true,
		Account: "auto", HookNeeds: "node, task",
		Take:    &ledger.Take{Job: "check", Command: "task check", Start: at, End: at.Add(time.Minute), WaitedS: 9},
		Machine: "box", RunID: "r-1", Class: "full", Region: "eu", Tenant: "acme-co",
	}
	// the chain's own, which the store gives the line
	chains := map[string]bool{"Seq": true, "PayloadDigest": true, "PrevHash": true, "Hash": true}
	v := reflect.ValueOf(l)
	for i := range v.NumField() {
		if f := v.Type().Field(i); f.IsExported() && !chains[f.Name] && v.Field(i).IsZero() {
			t.Fatalf("ledger.Line's %s is empty here: set it, so it is shown to come back", f.Name)
		}
	}
	return l
}

func recordLine(t *testing.T, w *Writer, l ledger.Line) error {
	t.Helper()
	b, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	return w.RecordLine(t.Context(), "acme", b)
}

// A line recorded unsealed comes back with every member it had, sealed as
// the next link of its machine's chain.
//
// What it costs when this fails: a command's line loses what it said on its
// way into the table, or the chain does not check.
func TestARecordedLineComesBackWhole(t *testing.T) {
	t.Parallel()
	w := openChained(t)
	want := wholeLine(t)
	for range 2 {
		if err := recordLine(t, w, want); err != nil {
			t.Fatal(err)
		}
	}
	got := chainOf(t, w)
	if len(got) != 2 {
		t.Fatalf("%d lines, want 2", len(got))
	}
	for i, l := range got {
		if l.Seq != int64(i+1) || l.Hash == "" || l.PayloadDigest == "" {
			t.Errorf("line %d is not sealed in its place: seq %d, hash %q", i+1, l.Seq, l.Hash)
		}
		a, err := ledger.Payload(l)
		if err != nil {
			t.Fatal(err)
		}
		expect := want
		expect.Seq = int64(i + 1)
		b, err := ledger.Payload(expect)
		if err != nil {
			t.Fatal(err)
		}
		if string(a) != string(b) {
			t.Errorf("line %d came back as\n%s\nwant\n%s", i+1, a, b)
		}
	}
}

// The store takes the shapes of secrets out of a reason before it seals
// the line, and takes no line that is sealed already, is another fleet's or
// names no machine.
//
// What it costs when this fails: a token is kept in the ledger for good, or
// one fleet's ledger holds another's line.
func TestTheStoreRefusesALineItCannotSeal(t *testing.T) {
	t.Parallel()
	w := openChained(t)
	token := "ghp_" + strings.Repeat("a1B2", 9)
	l := wholeLine(t)
	l.Reason = "pushed with " + token
	if err := recordLine(t, w, l); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*ledger.Line){
		"sealed already": func(l *ledger.Line) { l.Seq = 7 },
		"another fleet":  func(l *ledger.Line) { l.Project = "tidy" },
		"no machine":     func(l *ledger.Line) { l.Machine = "" },
		"no action":      func(l *ledger.Line) { l.Action = "" },
	} {
		bad := wholeLine(t)
		change(&bad)
		if err := recordLine(t, w, bad); !errors.Is(err, spec.ErrRefusedRow) {
			t.Errorf("%s: %v, want spec.ErrRefusedRow", name, err)
		}
	}
	got := chainOf(t, w)
	if len(got) != 1 || strings.Contains(got[0].Reason, token) {
		t.Errorf("the chain holds %q, want the one line, its token taken out", said(got))
	}
}

// A read after a seq of one machine's chain is the links past it, and
// nothing once the reader holds the head.
//
// What it costs when this fails: a watch that asks what is new is sent the
// whole ledger every time, or misses the line it waits for.
func TestTheLedgerAfterASeqIsWhatFollowsIt(t *testing.T) {
	t.Parallel()
	w := openChained(t)
	for _, reason := range []string{"one", "two", "three"} {
		if err := w.RecordLine(t.Context(), "acme", []byte(`{"project":"acme","machine":"box","action":"sent","at":"2026-01-02T03:04:05Z","reason":"`+reason+`"}`)); err != nil {
			t.Fatal(err)
		}
	}
	for after, want := range map[uint64]int{0: 3, 2: 1, 3: 0} {
		var b bytes.Buffer
		if err := w.LedgerAfter(t.Context(), "box", after, &b); err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(b.String(), "\n"); got != want || (want == 1 && !strings.Contains(b.String(), `"three"`)) {
			t.Errorf("after %d: %d lines %q, want %d, the newest ones", after, got, b.String(), want)
		}
	}
}

// SealLine answers with the bytes LedgerAfter writes for the line, whatever
// the line holds, and with none for a line it refuses.
//
// What it costs when this fails: who adds the answer to the ledger it holds
// has another ledger than the one stored, and its chain does not check.
func TestASealedLinesAnswerIsTheLineAsTheLedgerHoldsIt(t *testing.T) {
	t.Parallel()
	w := openChained(t)
	whole, err := json.Marshal(wholeLine(t))
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range []string{
		string(whole),
		`{"project":"acme","machine":"box","action":"sent","at":"2026-01-02T03:04:05.123456789+01:00","agent":"","reason":"a <b> & é"}`,
		`{"project":"acme","machine":"box","agent":"builder-1","action":"parked","at":"2026-01-02T03:04:05Z","class":"redacted","new":[1,null]}`,
	} {
		got, err := w.SealLine(t.Context(), "acme", []byte(line))
		if err != nil {
			t.Fatal(err)
		}
		var want bytes.Buffer
		if err := w.LedgerAfter(t.Context(), "box", uint64(i), &want); err != nil {
			t.Fatal(err)
		}
		if len(got) == 0 || string(got) != want.String() {
			t.Errorf("line %d answered %q\nthe ledger holds %q", i+1, got, want.String())
		}
	}
	if got, err := w.SealLine(t.Context(), "acme", []byte(`{"project":"tidy","machine":"box","action":"sent","at":"2026-01-02T03:04:05Z"}`)); !errors.Is(err, spec.ErrRefusedRow) || got != nil {
		t.Errorf("a refused line answered %q, %v", got, err)
	}
}
