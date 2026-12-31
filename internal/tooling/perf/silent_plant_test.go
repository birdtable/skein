package perf

import (
	"fmt"
	"strings"
	"testing"
)

// A plant is red only where its figure is read, held to a limit, over it, and
// at least what the plant adds. Each way it is not is its own line, and a
// table the limits do not name is held to the rows' limit of any table.
//
// What it costs when this fails: the hosted run says its limits catch a
// regression that one of them let through.
func TestAPlantIsRedOnlyOverItsLimitAndByItsOwnSize(t *testing.T) {
	t.Parallel()
	limits := SilentLimits{
		SilentCPU:     {"engine": {Limit: new(0.4)}, "worker": {Limit: new(0.4)}},
		SilentWakeups: {"engine": {Target: new(1.0)}},
		SilentMemory:  {"engine": {Limit: new(400.0)}, "worker": {Limit: new(150.0)}},
		SilentRows:    {anyTable: {Limit: new(0.0)}},
	}
	measured := []Figure{
		{Name: SilentCPU, Of: "engine", Value: 0.6, Read: true},
		{Name: SilentCPU, Of: "worker", Value: 0.45, Read: true},
		{Name: SilentWakeups, Of: "engine", Value: 900, Read: true},
		{Name: SilentMemory, Of: "engine", Value: 380, Read: true},
		{Name: SilentMemory, Of: "worker", Unread: "refused"},
		{Name: SilentRows, Of: "events", Value: 60, Read: true},
	}
	plants := []Plant{
		{SilentCPU, "engine", 0.5}, {SilentCPU, "worker", 0.5}, {SilentWakeups, "engine", 150},
		{SilentMemory, "engine", 320}, {SilentMemory, "worker", 160}, {SilentRows, "events", 60}, {SilentRows, "ledger", 60},
	}
	want := []string{
		"worker cpu_core_pct: the plant is not red: 0.45 is less than the plant adds, 0.5",
		"engine wakeups_per_s: the plant is not red: no limit holds it",
		"engine memory_mb: the plant is not red: 380 is within its limit of 400",
		"worker memory_mb: the plant is not red: unread (refused)",
		"ledger rows_per_hour: the plant is not red: unread (not measured)",
	}
	if got := CheckPlanted(measured, limits, plants); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the plants let through:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Each planted program is over the CPU limit of each model silent.json lists,
// read as the lowest the plant can: what the model's limit was set from, and
// what the plant adds. On a model with no limit the plant is not red for
// that, and one that moved the figure by less than it adds still is.
//
// What it costs when this fails: a limit of one model is raised past what a
// planted regression reads, or a new kind of runner reds every planted run.
func TestThePlantIsRedOnEachListedCPU(t *testing.T) {
	t.Parallel()
	limits, err := ReadSilentLimits()
	if err != nil {
		t.Fatal(err)
	}
	for _, of := range silentPrograms() {
		t.Run(of, func(t *testing.T) {
			t.Parallel()
			plantIsRedOnEachListedCPU(t, limits, of)
		})
	}
}

func plantIsRedOnEachListedCPU(t *testing.T, limits SilentLimits, of string) {
	t.Helper()
	const adds = 0.5
	plants := []Plant{{SilentCPU, of, adds}}
	at := func(v float64) []Figure { return []Figure{{Name: SilentCPU, Of: of, Value: v, Read: true}} }
	for cpu, most := range limits[SilentCPU][of].ByCPU {
		if got := CheckPlanted(at(most/1.25+adds), limits.On(cpu), plants); len(got) != 0 {
			t.Errorf("%s: %q", cpu, got)
		}
		want := fmt.Sprintf("%s cpu_core_pct: the plant is not red: %s is within its limit of %s", of, figureNum(most), figureNum(most))
		if got := CheckPlanted(at(most), limits.On(cpu), plants); len(got) != 1 || got[0] != want {
			t.Errorf("%s: a plant within the limit: %q, want %q", cpu, got, want)
		}
	}
	other := limits.On("Acme Two")
	if got := CheckPlanted(at(adds+0.1), other, plants); len(got) != 0 {
		t.Errorf("on a CPU with no limit: %q", got)
	}
	if got := CheckPlanted(at(adds-0.1), other, plants); len(got) != 1 || !strings.Contains(got[0], "is less than the plant adds, 0.5") {
		t.Errorf("a plant that moved nothing, on a CPU with no limit: %q", got)
	}
	if got := CheckPlanted(at(3), limits.On(""), plants); len(got) != 1 || !strings.Contains(got[0], "no limit holds it") {
		t.Errorf("a CPU not read: %q", got)
	}
}
