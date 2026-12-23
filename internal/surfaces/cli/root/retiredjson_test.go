package root

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/reasons"
)

// A retired command, flag or form given --json answers with its one object
// alone on stdout, the reason renamed, and the line that names today's on
// stderr.
//
// What it costs when this fails: a script on an old name parses the refusal
// for its answer, fails on that, and its log never says which name to type.
func TestARetiredNameAnswersInJSON(t *testing.T) { //nolint:paralleltest // it swaps os.Args and the process's streams, as the binary has them
	for line, want := range map[string]string{
		"park hub --json":                 "now skein agent pause",
		"stop --all --json":               "now skein fleet stop",
		"team core --json":                "now skein team update",
		"agent --project acme --json":     "skein --project: now --fleet",
		"fleet show --json --project one": "skein --project: now --fleet",
	} {
		out, errOut, code := runStreams(t, strings.Fields(line))
		var d struct {
			Reason *string  `json:"reason"`
			Lines  []string `json:"lines"`
		}
		if err := json.Unmarshal([]byte(out), &d); err != nil {
			t.Errorf("%s: stdout is no one object: %v\n%s", line, err, out)
			continue
		}
		if code != 2 || d.Reason == nil || *d.Reason != string(reasons.CauseRenamed) || !strings.Contains(errOut, want) || !strings.Contains(strings.Join(d.Lines, "\n"), want) {
			t.Errorf("%s: exit %d answered %s\nits lines and stderr should both name %q:\n%s", line, code, out, want, errOut)
		}
	}
}
