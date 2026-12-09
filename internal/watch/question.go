package watch

// A question the ask guard recorded in an unattended state: the
// agent went on with its own default, and its question is told once to its
// lead, kept as a record, and routed to a person only where the state's
// tell lists asks; while unattended, the person's row is cut until someone
// watches. The answer is `skein send <agent> ... --decides <key>`, which the
// notice's line names (notice.DecideLine).

import (
	"strings"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Question is a recorded question's finding.
const Question = "asked a person and went on"

// questionFindings are a's recorded questions among events, one finding
// each, dated when it was asked: of any session of a's, since a question
// outlives the session that asked it.
func questionFindings(a Agent, events []spec.SpoolEvent) []Finding {
	lead := a.Parent
	if lead == formation.Operator {
		lead = ""
	}
	var out []Finding
	for _, e := range events {
		if e.Agent != a.Name || e.Kind != spec.SpoolGuardDecision || e.Str("guard") != spec.GuardAskName || e.Str("decision") != spec.GuardRecord {
			continue
		}
		q := e.Str(spec.KeyQuestion)
		if q == "" {
			q = "the question was not in the payload"
		}
		out = append(out, Finding{Agent: a.Name, Kind: Question, Since: e.TS, Lead: lead, Operator: true, Detail: q})
	}
	return out
}

// questionKept is whether key is a recorded question's: its rows stay open
// until it is answered, whatever a round reads, so it is told once.
func questionKept(key string) bool {
	_, rest, ok := strings.Cut(key, "|")
	return ok && strings.HasPrefix(rest, Question+"|")
}
