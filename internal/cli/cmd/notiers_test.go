package cmd

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// check, status, the status read from what the Engine keeps, and doctor each
// say of a roster whose [runs] names no tiers that no train line proves a tree,
// with the line to add, and say nothing of one that names them.
//
// What it costs when this fails: a project that updates skein finds its
// landings refused with nothing having said why.
func TestARosterWithNoTiersIsSaidByCheckStatusAndDoctor(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	for _, tiers := range []string{"", "tiers = [\"race\"]\n"} {
		p := newProject(t, strings.Replace(fmt.Sprintf(twoAgents, 2), "[agents]", "[runs]\nrepo = \"acme/hq\"\n"+tiers+"\n[agents]", 1))
		d := envDirs(t)
		f := loadedRoster(d, p.file).Formation
		checked, _ := capture(t, func() int { return Check(p.file) })
		st, code := ReadStatus(t.Context(), d, p.file)
		if code != 0 {
			t.Fatalf("status: exit %d", code)
		}
		var kept StatusReport
		markKept(t.Context(), d, f, &kept)
		live, _ := capture(t, func() int { printWarnings(st, ""); return 0 })
		held, _ := capture(t, func() int { printWarnings(kept, ""); return 0 })
		doctor := strings.Join(ReadDoctor(context.Background(), time.Now, p.file).Warnings, "\n")
		for name, said := range map[string]string{"check": checked, "status": live, "status from the Engine": held, "doctor": doctor} {
			said = strings.Join(strings.Fields(said), " ")
			if got := strings.Contains(said, "no train line proves a tree: add tiers = ["); got != (tiers == "") {
				t.Errorf("%s with %q said:\n%s", name, tiers, said)
			}
		}
	}
}
