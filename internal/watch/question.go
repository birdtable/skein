package watch

// A question the ask guard recorded in an unattended state: the
// agent went on with its own default, and its question is told once to its
// lead, kept as a record, and routed to a person only where the state's
// tell lists asks; while unattended, the person's row is cut until someone
// watches. The answer is `skein send <agent> ... --decides <key>`, which the
// notice's line names (notice.DecideLine).

import (
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/domain/notice"
	formation "github.com/birdtable/skein/internal/domain/roster"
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

// An Asked is a question an agent's ask guard kept, told and not closed: who
// asked, the key its answer names (skein's --decides), when and what.
type Asked struct {
	Agent, Key, Text string
	At               time.Time
}

// AskedOf is the recorded questions among rows, a fleet's open notices, the
// newest first and each once, however many were told of it. An answer closes
// no row, so whether one was answered is the ledger's to say.
func AskedOf(rows []spec.Notice) []Asked {
	seen := map[string]bool{}
	var out []Asked
	for _, n := range rows {
		_, since, ok := strings.Cut(n.Ask, "|"+Question+"|")
		if !ok || seen[n.Ask] {
			continue
		}
		seen[n.Ask] = true
		at, err := time.Parse(time.RFC3339, since)
		if err != nil {
			at = n.Created
		}
		text := strings.TrimSuffix(n.Text, " "+notice.DecideLine(n.Agent, n.Ask))
		out = append(out, Asked{Agent: n.Agent, Key: n.Ask, At: at, Text: strings.TrimPrefix(text, n.Agent+" "+Question+": ")})
	}
	slices.SortStableFunc(out, func(a, b Asked) int { return b.At.Compare(a.At) })
	return out
}
