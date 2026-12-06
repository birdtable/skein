package machine

import "testing"

// The machine says its memory, its cores and what a new process could
// have, and what it did not say is listed, never 0 (R5). Two tests read this
// once, one for memory in use and one for available memory; they are one
// read of the same machine (#868).
func TestThisMachineSaysWhatItReadAndWhatItDidNot(t *testing.T) {
	i := Read(t.TempDir())
	if i.RAM <= 0 || i.Cores <= 0 {
		t.Errorf("%+v", i)
	}
	if i.Used == nil && len(i.Unread) == 0 {
		t.Error("memory in use unread, and nothing says so")
	}
	if i.Available == nil && len(i.Unread) == 0 {
		t.Errorf("no available memory and nothing unread: %+v", i)
	}
}

// Info's words and [memory]'s are one scale of three, and a word that is
// neither is -1, never normal.
func TestPressureWordsAreOneScale(t *testing.T) {
	for w, want := range map[string]int{"normal": 0, "warn": 1, "elevated": 1, "critical": 2, "high": 2, "": -1, "calm": -1} {
		if got := PressureLevel(w); got != want {
			t.Errorf("%q: %d, want %d", w, got, want)
		}
	}
	if p := Pressure("elevated"); p.Word != "elevated" || p.Level != 1 {
		t.Errorf("the guard's pressure: %+v", p)
	}
}
