package hooks

import "testing"

// A shell setting or a word that changes nothing about where a push runs, or
// whether there is one, holds nothing; the same beside what does is held.
//
// What it costs when this fails: an ordinary line is refused, or a push the
// phase holds goes through.
func TestTheGateHoldsOnlyWhatMayPushElsewhere(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		line   string
		denied bool
	}{
		{"unset CDPATH; cd /work/hq && git push", false},
		{"unset CDPATH; cd /work/shop && git push", true},
		{"CDPATH= cd /work/hq && git push", false},
		{"CDPATH= cd /work/shop && git push", true},
		{`CDPATH="" && cd ../hq && git push`, false},
		{"CDPATH=/work cd /work/hq && git push", false},
		{"CDPATH=/work cd shop && git push", true},
		{"git commit -m 'note on CDPATH=/work' && cd ../hq && git push", false},
		{`git commit -m "$(cat <<'EOF'` + "\nnote on CDPATH=/work\nEOF\n" + `)" && cd ../hq && git push`, false},
		{"git commit -m 'note' && CDPATH=/work cd ../hq && git push", true},
		{"git commit -m 'why sh -P differs' && cd /work/hq && git push", false},
		{"git commit -m 'why' && sh -P -c 'cd /work/hq && git push'", true},
		{`"$PY" report.py 'ready to push'`, false},
		{`"$PY" report.py push`, true},
		{`"$SH" -ec 'push it'`, true},
		{`$run 'cd /work/shop && git push'`, true},
		{"$g stash push -m x", false},
		{"$g -C /work/shop stash push", false},
		{"$g push stash", true},
	} {
		t.Run(c.line, func(t *testing.T) {
			t.Parallel()
			if r := pausedGate(t, driven(c.line)); (r.Deny != "") != c.denied {
				t.Errorf("%q: denied %q, want denied %v", c.line, r.Deny, c.denied)
			}
		})
	}
}
