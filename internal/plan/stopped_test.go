package plan

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// What a stop holds down the plan leaves, crashed or not running,
// and a running one stays as it is; a release lets one go or all, and the
// file goes with the last.
func TestTheStopsHoldAgentsDown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "acme", "stopped.json")
	if h, err := ReadStopped(path); err != nil || len(h) != 0 {
		t.Fatalf("no file: %v %v", h, err)
	}
	if err := HoldStopped(path, []string{"hub", "builder-2"}, "stop --all", t0); err != nil {
		t.Fatal(err)
	}
	if err := HoldStopped(path, []string{"shop-lead"}, "stop", t0); err != nil {
		t.Fatal(err)
	}
	h, err := ReadStopped(path)
	if err != nil || len(h) != 3 || h["hub"].By != "stop --all" || h["shop-lead"].By != "stop" || !h["hub"].At.Equal(t0) {
		t.Fatalf("%+v %v", h, err)
	}

	hub, b2, lead := agent("hub", "lead", "", "", 0, 0), agent("builder-2", "builder", "", "", 0, 0), agent("shop-lead", "lead", "", "", 0, 0)
	hub.Stopped, b2.Stopped = "held down by skein stop --all", "held down by skein stop --all"
	agents := []Agent{hub, b2, lead}
	obs := map[string]Observed{"builder-2": {State: contract.StoppedUnexpectedly, Session: "s1", Conversation: spec.Yes}}
	p := Make(context.Background(), World{Project: "acme", Agents: agents, Observed: obs}, guards(9), t0)
	for _, a := range p.Actions {
		want := Leave
		if a.Agent == "shop-lead" {
			want = Start
		}
		if a.Do != want || (want == Leave && a.Reason != "held down by skein stop --all") {
			t.Errorf("%s: %s %q", a.Agent, a.Do, a.Reason)
		}
	}

	if out, err := ReleaseStopped(path, []string{"hub", "nobody"}); err != nil || !slices.Equal(out, []string{"hub"}) {
		t.Errorf("one: %v %v", out, err)
	}
	if out, err := ReleaseStopped(path, nil); err != nil || !slices.Equal(out, []string{"builder-2", "shop-lead"}) {
		t.Errorf("all: %v %v", out, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the file outlived its last hold: %v", err)
	}
	if out, err := ReleaseStopped(path, nil); err != nil || out != nil {
		t.Errorf("nothing held: %v %v", out, err)
	}
	_ = os.WriteFile(path, []byte("{not json"), 0o600)
	if _, err := ReadStopped(path); err == nil {
		t.Error("a file that does not read held nothing")
	}
}

// A person's stop outranks a park and an idle stand-down. Written
// over it, either one keeps the stop, so a note never wakes what a person
// stopped; LetGo, which undoes a park or a stand-down and follows a wake,
// drops only an asleep or parked hold, never the stop.
//
// What it costs when this fails: a park during a stand-down turns skein stop
// --all's hold into a park, and the watch starts the agent again on its next
// held note, as it did.
func TestAPersonsStopOutranksAParkAndAStandDown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "acme", "stopped.json")
	if err := HoldStopped(path, []string{"hub", "builder-2"}, "stop --all", t0); err != nil {
		t.Fatal(err)
	}
	if err := HoldParked(path, "hub", "operator", "", t0); err != nil {
		t.Fatal(err)
	}
	if err := HoldAsleep(path, "builder-2", "idle_timeout", t0); err != nil {
		t.Fatal(err)
	}
	if err := HoldParked(path, "shop-lead", "operator", "", t0); err != nil {
		t.Fatal(err)
	}
	h, err := ReadStopped(path)
	if err != nil || h["hub"].Reason != "" || h["hub"].By != "stop --all" || h["builder-2"].Reason != "" || h["shop-lead"].Reason != Parked {
		t.Fatalf("holds: %+v %v", h, err)
	}

	for _, a := range []string{"hub", "builder-2", "shop-lead", "nobody"} {
		if err := LetGo(path, a); err != nil {
			t.Fatalf("let %s go: %v", a, err)
		}
	}
	h, err = ReadStopped(path)
	if err != nil || len(h) != 2 || h["hub"].By != "stop --all" || h["builder-2"].By != "stop --all" {
		t.Errorf("after LetGo: %+v %v", h, err)
	}
}
