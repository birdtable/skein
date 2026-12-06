package states

import (
	"strings"
	"testing"
)

// declared is a roster's names, made up: two kinds, two agents, one repo.
func declared() Declared {
	return Declared{
		Roles:  []string{"builder", "reviewer"},
		Agents: []string{"hub", "builder-2"},
		Repos:  []string{"acme/web"},
	}
}

// Each of the four cases is refused at its own line, naming the nearest
// declared name: a role no kind declares, a repo the roster does not hold,
// an ask name that is no agent, kind or role, and a state named twice. A
// clean state reports nothing, and "*" passes in every list.
//
// What it costs when this fails: a state's typo lets nobody start, push
// or ask while check passes it, so the state holds what it was written to
// allow, unseen (R9).
func TestEachCaseIsReportedAtItsLine(t *testing.T) {
	t.Parallel()
	clean := State{Name: "building", File: "skein.toml", Line: 10, Roles: []string{"*", "builder"}, Repos: []string{"acme/web"}, Ask: []string{"hub", "reviewer"}, Unattended: true, Lines: map[string]int{KeyRoles: 11}}
	if finds := Check([]State{clean}, declared()); len(finds) != 0 {
		t.Errorf("a clean state: %s", Lines(finds))
	}
	open := State{Name: "release", File: "skein.toml", Line: 20, Roles: []string{Any}, Repos: []string{Any}}
	if finds := Check([]State{open}, declared()); len(finds) != 0 {
		t.Errorf(`a state of "*": %s`, Lines(finds))
	}

	bad := []State{
		clean,
		{Name: "review", File: "skein.toml", Line: 30, Roles: []string{"reviewerr"}, Repos: []string{"acme/wbe"}, Ask: []string{"hbu"}, Lines: map[string]int{KeyRoles: 31, KeyRepos: 32, KeyAsk: 33}},
		{Name: "building", File: "skein.toml", Line: 40},
	}
	want := []string{
		`skein.toml:31: refused: states.review.roles: "reviewerr" is no role or kind the roster declares. Did you mean reviewer?`,
		`skein.toml:32: refused: states.review.repos: "acme/wbe" is no repo the roster holds. Did you mean acme/web?`,
		`skein.toml:33: refused: states.review.ask: "hbu" is no agent, kind or role the roster declares. Did you mean hub?`,
		`skein.toml:40: refused: states.building is written twice, first at line 10: one table per state`,
	}
	finds := Check(bad, declared())
	if got := Lines(finds); got != strings.Join(want, "\n") {
		t.Errorf("findings:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
	if !Refused(finds) {
		t.Error("the four cases did not stop check")
	}
}

// An unattended state whose ask is "*" is told, not refused: the ask guard
// then lets every agent ask a person. The same list in an attended state
// says nothing.
//
// What it costs when this fails: a night run is written to hold questions
// and holds none unseen, or check refuses a roster for a warning.
func TestAnUnattendedStateAskingEveryoneIsAWarning(t *testing.T) {
	t.Parallel()
	s := State{Name: "building", File: "skein.toml", Line: 10, Ask: []string{Any}, Unattended: true, Lines: map[string]int{KeyAsk: 13}}
	finds := Check([]State{s}, declared())
	if len(finds) != 1 || finds[0].Severity != Warn || finds[0].Line != 13 || finds[0].Key != KeyAsk || Refused(finds) {
		t.Errorf("unattended, ask \"*\": %s", Lines(finds))
	}
	s.Unattended = false
	if finds := Check([]State{s}, declared()); len(finds) != 0 {
		t.Errorf("attended, ask \"*\": %s", Lines(finds))
	}
}
