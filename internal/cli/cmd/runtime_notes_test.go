package cmd

import (
	"fmt"
	"strings"
	"testing"
)

// What Claude is not known to do whole, messaging partial and a shared MCP
// server off, is doctor's to say: a start's plan says neither.
//
// What it costs when this fails: every start ends in two lines its reader can
// do nothing about, or nothing says what the runtime is not known to carry.
func TestDoctorSaysWhatTheRuntimeIsNotKnownToDoAndAStartDoesNot(t *testing.T) { //nolint:paralleltest // serial: it swaps con.DryRun()
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	dryRun(t, true)
	plan, _ := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
	doctor, _ := capture(t, func() int { return Doctor(DoctorOptions{File: p.file}) })
	for _, want := range []string{"messaging is partial: ", "a shared MCP server is off: "} {
		if strings.Contains(plan, want) {
			t.Errorf("the plan says %q:\n%s", want, plan)
		}
		if !strings.Contains(doctor, want) {
			t.Errorf("doctor does not say %q:\n%s", want, doctor)
		}
	}
}
