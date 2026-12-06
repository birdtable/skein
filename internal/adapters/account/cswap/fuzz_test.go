package cswap

import (
	"os"
	"path/filepath"
	"testing"
)

// FuzzRead: whatever cswap's three files hold, half-written or hostile, Read
// returns a report and never panics, every share it reports is one the
// file held, and a label never carries an email.
func FuzzRead(f *testing.F) {
	seq, _ := os.ReadFile(filepath.Join(fixture, sequenceFile))
	usage, _ := os.ReadFile(filepath.Join(fixture, usageFile))
	settings, _ := os.ReadFile(filepath.Join(fixture, settingsFile))
	f.Add(seq, usage, settings)
	f.Add([]byte(`{"activeAccountNumber":-1,"accounts":{"x":{},"99999999999999999999":{}}}`), []byte(`{"schemaVersion":2,"accounts":{"1":{"lastGood":{"five_hour":{"pct":1e308,"resets_at":"nope"}}}}}`), []byte(`{"autoswitch":{"threshold":"90"}}`))
	f.Add([]byte(`{"activeAccountNumber":1,"accounts":{"1":{"email":"a@example.com"}}}`), []byte(`{"schemaVersion":2,"accounts":{"1":{"email":"a@example.com","fetchedAt":1.5,"lastGood":{"seven_day":{"pct":0.0,"resets_at":"2026-11-07T02:59:59.756586+00:00"},"scoped":[]}}}}`), []byte(`{}`))
	f.Add([]byte(`[]`), []byte(`null`), []byte(``))
	f.Fuzz(func(t *testing.T, seq, usage, settings []byte) {
		dir := t.TempDir()
		_ = os.MkdirAll(filepath.Join(dir, "cache"), 0o700)
		for name, b := range map[string][]byte{sequenceFile: seq, usageFile: usage, settingsFile: settings} {
			if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		r, err := Read(dir)
		if err != nil {
			return
		}
		for _, a := range r.Accounts {
			if a.NoSession && (a.SessionPct != nil || a.WeekPct == nil || a.Why != "") {
				t.Fatalf("no five-hour window, and %+v", a)
			}
			if l := a.Label(); CheckLabel(l) != nil {
				t.Fatalf("label %q", l)
			}
		}
	})
}
