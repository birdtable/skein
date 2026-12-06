package record

import (
	"slices"
	"strings"
	"testing"
)

// A view reads only what the registry holds: one that reads a table no
// file registered is refused, named with the table and the view, and is
// not added; one that reads registered tables, or a registered view, is
// added and listed (12.3).
//
// What it costs when this fails: a view over a table that a rename or a
// typo left behind is registered, and fails only when a dialect runs it.
func TestViewReadsKnownTables(t *testing.T) {
	good := View{Name: "zz_steps_v", SQL: `SELECT s.id, count(a.id) AS calls FROM steps s LEFT JOIN api_calls a ON a.step_id = s.id GROUP BY s.id`,
		Reads: []string{"steps", "api_calls"}, Returns: []string{"id", "calls"}}
	over := View{Name: "zz_busy_v", SQL: `SELECT id FROM zz_steps_v WHERE calls > @n`, Reads: []string{"zz_steps_v"}, Returns: []string{"id"}}
	unknown := View{Name: "zz_lost_v", SQL: `SELECT id FROM prompts`, Reads: []string{"prompts"}, Returns: []string{"id"}}
	t.Cleanup(func() {
		mu.Lock()
		for _, v := range []View{good, over, unknown} {
			delete(views, v.Name)
		}
		mu.Unlock()
	})
	err := AddView(unknown)
	if err == nil || !strings.Contains(err.Error(), "view zz_lost_v reads prompts") {
		t.Errorf("a view reading a table not in the registry: %v", err)
	}
	if err := AddView(good); err != nil {
		t.Fatalf("a view reading registered tables: %v", err)
	}
	if err := AddView(over); err != nil {
		t.Errorf("a view reading a registered view: %v", err)
	}
	names := func() (out []string) {
		for _, v := range Views() {
			out = append(out, v.Name)
		}
		return out
	}
	if got := names(); slices.Contains(got, unknown.Name) || !slices.Contains(got, good.Name) || !slices.Contains(got, over.Name) {
		t.Errorf("Views() = %v, want the two added and not the one refused", got)
	}
	for _, c := range []struct {
		v    View
		says string
	}{
		{good, "zz_steps_v: the name is registered already"},
		{View{Name: "steps", SQL: `SELECT id FROM sessions`, Reads: []string{"sessions"}, Returns: []string{"id"}}, "steps: the name is registered already"},
		{View{Name: "zz_x_v", SQL: `SELECT id FROM steps`, Reads: []string{"steps", "sessions"}, Returns: []string{"id"}}, "says it reads sessions, which its SQL does not name"},
		{View{Name: "zz_x_v", SQL: `SELECT rowid FROM steps`, Reads: []string{"steps"}, Returns: []string{"rowid"}}, "view zz_x_v: rowid is outside the SQL subset"},
		{View{Name: "zz_x_v", SQL: `SELECT id FROM steps`, Reads: []string{"steps"}}, "returns no column"},
	} {
		if err := AddView(c.v); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("AddView(%s) = %v, want it to say %q", c.v.Name, err, c.says)
		}
	}
}
