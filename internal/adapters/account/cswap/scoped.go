package cswap

// The model-scoped weekly windows: since 30 Oct 2026 a plan
// can have a weekly limit for one model beside the week across all models,
// and cswap writes it as lastGood's scoped list, [{name, pct, resets_at}].
// Each is read by its name into the account, apart from the all-models
// week; a share that was not read is nil, never 0, and a list that cannot
// be read is unread, said, never an empty list. Which window holds a
// start is the account guard's to decide.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"
)

// A Scoped is one model-scoped weekly window, by the name cswap gives it.
// Pct and Reset are nil where the row did not hold them.
type Scoped struct {
	Name  string
	Pct   *float64
	Reset *time.Time
}

// readScoped is lastGood's scoped list, raw as the file holds it: no key or
// null is none, nil and ""; a list of rows each with a name is read; any
// other shape is unread, nil and why.
func readScoped(raw json.RawMessage) ([]Scoped, string) {
	if len(bytes.TrimSpace(raw)) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, ""
	}
	var rows []struct {
		Name     *string  `json:"name"`
		Pct      *float64 `json:"pct"`
		ResetsAt string   `json:"resets_at"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, "the scoped windows are not a list of windows: " + err.Error()
	}
	out := make([]Scoped, 0, len(rows))
	for i, r := range rows {
		if r.Name == nil || *r.Name == "" {
			return nil, fmt.Sprintf("scoped window %d has no name", i+1)
		}
		out = append(out, Scoped{Name: *r.Name, Pct: r.Pct, Reset: parseTime(r.ResetsAt)})
	}
	return out, ""
}

// ScopedWindow is a's scoped window called name, and false where the
// reading holds none of that name.
func (a Account) ScopedWindow(name string) (Scoped, bool) {
	for _, s := range a.Scoped {
		if s.Name == name {
			return s, true
		}
	}
	return Scoped{}, false
}
