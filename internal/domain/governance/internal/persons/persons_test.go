package persons

import "testing"

// What it costs when this fails: a project turns on per-person metrics on a
// machine whose owner locked them off (ruling 11).
func TestPersonsSwitch(t *testing.T) {
	for _, c := range []struct {
		name            string
		project, locked bool
		want            bool
	}{
		{"unset is off", false, false, false},
		{"the project sets it", true, false, true},
		{"the lock wins over the project", true, true, false},
		{"locked and unset is off", false, true, false},
	} {
		if got := On(c.project, c.locked); got != c.want {
			t.Errorf("%s: On(%v, %v) = %v, want %v", c.name, c.project, c.locked, got, c.want)
		}
	}
}
