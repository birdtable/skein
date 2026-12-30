package spec

import (
	"errors"
	"fmt"
	"testing"
)

// Fakes that fill the Tracker, CI, Template and Accounts slots, held to the interfaces at
// compile time: a method dropped, renamed or retyped stops the package building under test.
type fakeTracker struct{}

func (fakeTracker) Items(Cursor) ([]WorkItem, Cursor, error) {
	return []WorkItem{{ExternalID: "1"}}, "c1", nil
}
func (fakeTracker) Fields(string) ([]FieldSpec, error) { return []FieldSpec{{Name: "state"}}, nil }
func (fakeTracker) WriteBack(WorkItem, string) error   { return nil }

type fakeCI struct{}

func (fakeCI) Runs(Cursor) ([]Proof, Cursor, error) { return nil, "", fmt.Errorf("ci: %w", ErrUnread) }

type fakeTemplate struct{}

func (fakeTemplate) Fetch(string, string) (Folder, error) { return Folder{Path: "acme-template"}, nil }
func (fakeTemplate) Verify(Folder, string) error          { return nil }
func (fakeTemplate) Diff(_, _ Folder) ([]Drift, error)    { return nil, nil }

type fakeAccounts struct{}

func (fakeAccounts) Reading(string) (Quota, error) { return Quota{None: true}, nil }
func (fakeAccounts) Classes() []Class              { return []Class{"subscription:a"} }
func (fakeAccounts) Movable(string) ([]Quota, bool, error) {
	return nil, false, fmt.Errorf("%w: no switcher", ErrUnmanaged)
}
func (fakeAccounts) Basis(string) (Basis, error) {
	return Basis{}, fmt.Errorf("home: %w", ErrUnread)
}

var (
	_ Tracker  = fakeTracker{}
	_ CI       = fakeCI{}
	_ Template = fakeTemplate{}
	_ Accounts = fakeAccounts{}
)

func TestTheTrackerCITemplateAndAccountsSlotsAreDeclared(t *testing.T) {
	t.Parallel()
	if items, cur, err := (fakeTracker{}).Items(""); err != nil || len(items) != 1 || cur != "c1" {
		t.Errorf("Items = %v, %q, %v", items, cur, err)
	}
	if _, _, err := (fakeCI{}).Runs(""); !errors.Is(err, ErrUnread) {
		t.Errorf("an unreadable CI is %v, not ErrUnread", err)
	}
	if f, _ := (fakeTemplate{}).Fetch("x", "v1"); f.Path != "acme-template" {
		t.Errorf("Fetch folder = %q", f.Path)
	}
	if q, err := (fakeAccounts{}).Reading("a"); err != nil || !q.None {
		t.Errorf("none is a declared answer: %+v, %v", q, err)
	}
	if _, err := (fakeAccounts{}).Basis("s"); !errors.Is(err, ErrUnread) {
		t.Errorf("an unknown home is %v, not ErrUnread", err)
	}
}
