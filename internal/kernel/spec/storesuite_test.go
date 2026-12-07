package spec

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
)

// memStore is an in-memory Store. Its flags are the ways a store breaks a
// promise, so the suite is seen to red.
type memStore struct {
	facts, claims [][]string
	keys          map[string]bool
	updateClaim   bool // Claim rewrites the row of the same entity and field
	notAtomic     bool // Put keeps the facts before the one it refuses
}

func newMem() *memStore { return &memStore{keys: map[string]bool{}} }

func (m *memStore) Put(_ context.Context, fs []Fact, _, _ string) error {
	var staged [][]string
	keys := map[string]bool{}
	for _, f := range fs {
		if f.Entity == "" || f.Field == "" {
			if m.notAtomic {
				m.facts = append(m.facts, staged...)
			}
			return fmt.Errorf("a fact needs an entity and a field")
		}
		k := strings.Join([]string{f.Entity, f.Field, f.Source, f.At.String()}, "\x00")
		if m.keys[k] || keys[k] {
			continue
		}
		keys[k] = true
		staged = append(staged, []string{f.Entity, f.Field, f.Value, f.Source})
	}
	for k := range keys {
		m.keys[k] = true
	}
	m.facts = append(m.facts, staged...)
	return nil
}

func (m *memStore) Claim(_ context.Context, e, f, v, src string, c Confidence) error {
	row := []string{e, f, v, src, strconv.Itoa(int(c))}
	if m.updateClaim {
		for i, r := range m.claims {
			if r[0] == e && r[1] == f {
				m.claims[i] = row
				return nil
			}
		}
	}
	m.claims = append(m.claims, row)
	return nil
}

func (m *memStore) Head(context.Context, string) (Head, error) {
	return Head{}, nil
}

func (m *memStore) Query(_ context.Context, view string, _ map[string]string, p Page) (Rows, error) {
	var all [][]string
	switch view {
	case ViewFacts:
		all = m.facts
	case ViewClaims:
		all = m.claims
	default:
		return Rows{}, fmt.Errorf("no view %q", view)
	}
	start := 0
	if p.Cursor != "" {
		start, _ = strconv.Atoi(p.Cursor)
	}
	end := len(all)
	if p.Limit > 0 && start+p.Limit < end {
		end = start + p.Limit
	}
	r := Rows{Rows: all[start:end]}
	if end < len(all) {
		r.Next = strconv.Itoa(end)
	}
	return r, nil
}

func (m *memStore) Append(context.Context, []byte) (Head, error) { return Head{}, ErrNotYet }
func (m *memStore) Subscribe(context.Context, map[string]string, string) (<-chan Fact, error) {
	return nil, ErrNotYet
}
func (m *memStore) Replicate(context.Context, string, string) (string, error) { return "", ErrNotYet }
func (m *memStore) Tombstone(context.Context, []byte) (Head, error)           { return Head{}, ErrNotYet }

// headNotYet is a store whose Head has not landed.
type headNotYet struct{ *memStore }

func (headNotYet) Head(context.Context, string) (Head, error) { return Head{}, ErrNotYet }

// recorder is a reporter that fails nothing and keeps what it was told.
type recorder struct{ errs []string }

func (r *recorder) Helper() {}
func (r *recorder) Errorf(f string, a ...any) {
	r.errs = append(r.errs, fmt.Sprintf(f, a...))
}

func TestSuite(t *testing.T) {
	Suite(t, func() Store { return newMem() })

	// The suite reds over a store that breaks a promise: each flag, the one
	// promise it breaks.
	for _, c := range []struct {
		name string
		mem  func(*memStore)
		want string
	}{
		{"Claim updates in place", func(m *memStore) { m.updateClaim = true }, "Claim"},
		{"a failed Put keeps part of the round", func(m *memStore) { m.notAtomic = true }, "failed Put"},
	} {
		t.Run("reds: "+c.name, func(t *testing.T) {
			var reds []string
			for _, p := range storePromises {
				m := newMem()
				c.mem(m)
				var r recorder
				p.check(&r, m)
				reds = append(reds, r.errs...)
			}
			if len(reds) == 0 || !strings.Contains(strings.Join(reds, "\n"), c.want) {
				t.Errorf("the suite did not red on %q: %v", c.name, reds)
			}
		})
	}
}

func TestErrNotYet(t *testing.T) {
	NotYet(t, func() Store { return newMem() }, "Append", "Subscribe", "Replicate", "Tombstone")

	// A store that returns nil for a call it does not do reds the case.
	var r recorder
	answersNotYet(&r, newMem(), "Head")
	if len(r.errs) != 1 || !strings.Contains(r.errs[0], "want ErrNotYet") {
		t.Errorf("Head answering nil did not red: %v", r.errs)
	}
	r = recorder{}
	answersNotYet(&r, headNotYet{newMem()}, "Head")
	if len(r.errs) != 0 {
		t.Errorf("Head answering ErrNotYet reded: %v", r.errs)
	}
	r = recorder{}
	answersNotYet(&r, newMem(), "Fly")
	if len(r.errs) != 1 {
		t.Errorf("an op that is no Store call did not red: %v", r.errs)
	}
}
