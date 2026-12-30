package cmd

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/nowline"
	"github.com/birdtable/skein/internal/kernel/forgelimit"
)

// While GitHub's limit for the login is used up, status and doctor both say
// so and until when; once the time has passed neither does.
//
// What it costs when this fails: the run log and the held notes stand still
// for up to an hour and nobody can see why.
func TestStatusAndDoctorSayGitHubsLimitIsUsedUp(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	p := newProject(t, logNowRoster)
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	now := time.Now()
	until := now.Add(20 * time.Minute)
	if err := forgelimit.Hold(envDirs(t).State, forgelimit.Core, now, until); err != nil {
		t.Fatal(err)
	}
	says := func() (status string, doctor bool) {
		t.Helper()
		var r StatusReport
		statusRead{dirs: envDirs(t)}.markEngine(t.Context(), fl.Roster, func(bool) string { return "" }, &r)
		return r.ForgeLimit, slices.ContainsFunc(ReadDoctor(t.Context(), time.Now, p.file).Warnings, func(w string) bool {
			return strings.Contains(w, "GitHub's limit") && strings.Contains(w, until.UTC().Format("15:04:05Z"))
		})
	}
	if status, doctor := says(); !strings.Contains(status, until.UTC().Format("15:04:05Z")) || !doctor {
		t.Errorf("status says %q, doctor says it: %v; want both to name the reset", status, doctor)
	}
	kept := nowline.Keeping(nowline.Runs{Repo: "acme/hq", Folder: "docs/runs"}, envDirs(t).State, fl.Roster.Project)
	if _, err := nowline.Hold(kept, nowline.Ask{Who: "hub", Text: "one", At: now}, "GitHub refuses"); err != nil {
		t.Fatal(err)
	}
	if status, _ := says(); !strings.Contains(status, "1 run-log line waits here") {
		t.Errorf("with a line waiting status says %q", status)
	}
	if err := forgelimit.Hold(envDirs(t).State, forgelimit.Core, now, now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if status, doctor := says(); status != "" || doctor {
		t.Errorf("past the reset status says %q, doctor says it: %v", status, doctor)
	}
}
