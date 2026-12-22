package guard

import "testing"

func TestAMisnamedRunnerIsHeldOnlyWhereItCouldMatter(t *testing.T) {
	t.Parallel()
	limited := HookPhase{Configured: true, Repos: []string{"acme/hq"}}
	for _, tc := range []struct {
		name, word string
		p          HookPhase
		strict     bool
		rules      []string
		deny       bool
	}{
		{"nothing limits", "env.exe", HookPhase{}, false, []string{"terraform apply *"}, false},
		{"the phase limits repos", "env.exe", limited, false, nil, true},
		{"a landing needs a verdict", "env.exe", HookPhase{}, true, nil, true},
		{"a rule names push", "env.exe", HookPhase{}, false, []string{"git push *"}, true},
		{"no such program", "", limited, true, []string{"git push *"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := Misnamed(tc.word, tc.p, tc.strict, tc.rules); got.Deny != tc.deny {
				t.Errorf("deny %v (%s), want %v", got.Deny, got.Reason, tc.deny)
			}
		})
	}
}
