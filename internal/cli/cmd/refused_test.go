package cmd

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/refused"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A write skein-database refused is named by status and by doctor.
//
// What it costs when this fails: the write is not sent again and nobody can
// see that it is missing.
func TestStatusAndDoctorNameARefusedWrite(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	p := newProject(t, logNowRoster)
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	w := refused.Write{Database: spec.DatabaseNameOf(fl.Roster.Project), Name: "BindSession", Why: "not this one", At: time.Now()}
	if err := refused.Keep(t.Context(), envDirs(t).State, w); err != nil {
		t.Fatal(err)
	}
	var r StatusReport
	statusRead{dirs: envDirs(t)}.markEngine(t.Context(), fl.Roster, func(bool) string { return "" }, &r)
	named := func(line string) bool {
		return strings.Contains(line, "BindSession") && strings.Contains(line, "not this one")
	}
	if !named(r.Refused) {
		t.Errorf("status says %q", r.Refused)
	}
	if warnings := ReadDoctor(t.Context(), time.Now, p.file).Warnings; !slices.ContainsFunc(warnings, named) {
		t.Errorf("doctor warns %q", warnings)
	}
}
