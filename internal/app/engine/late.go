package engine

// doctor's count of the tool calls the Engine did not answer in time.

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/dustin/go-humanize/english"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Late is how a fleet's tool calls fared for want of the Engine's answer,
// read from the hook's own lines: those the plain entry let through,
// answered alone, and those refused, each counted by its reason token.
type Late struct {
	Alone, Refused map[string]int
}

// LateOf counts steps, the tool.before lines, marked answered alone, and
// decisions, the guard.decision lines of the guard named engine that deny.
// Any other line counts nothing.
func LateOf(steps, decisions []spec.SpoolEvent) Late {
	l := Late{Alone: map[string]int{}, Refused: map[string]int{}}
	for _, e := range steps {
		if _, ok := e.Data[spec.KeyAnsweredAlone]; ok && e.Kind == spec.SpoolToolBefore {
			l.Alone[cmp.Or(e.Str(spec.KeyReasonCode), "unnamed")]++
		}
	}
	for _, e := range decisions {
		if e.Kind == spec.SpoolGuardDecision && e.Str("guard") == spec.GuardEngine && e.Str("decision") == "deny" {
			l.Refused[cmp.Or(e.Str(spec.KeyReasonCode), "unnamed")]++
		}
	}
	return l
}

// LateAnswers is doctor's line on project's tool calls the Engine did not
// answer in time over the hour to now, from src, skein-engine's rows: none
// when there were none or the Engine keeps none for project, and what could
// not be read when they can't be, never a 0 (R5).
func LateAnswers(src spec.EventSource, project string, now time.Time) []string {
	if project == "" {
		return nil
	}
	var read [2]spec.SpoolRead
	for i, kind := range []string{spec.SpoolToolBefore, spec.SpoolGuardDecision} {
		r, err := spec.ReadKind(src, project, kind, now.Add(-time.Hour), now)
		if err == nil && len(r.Unread) > 0 {
			err = fmt.Errorf("%s", r.Unread[0])
		}
		if err != nil {
			return []string{project + ", the last hour: whether the Engine answered its tool calls in time is unread: " + err.Error()}
		}
		read[i] = r
	}
	if line := LateOf(read[0].Events, read[1].Events).Line(project); line != "" {
		return []string{line}
	}
	return nil
}

// Line is doctor's line for project over the last hour, "" when no tool
// call went without the Engine's answer.
func (l Late) Line(project string) string {
	alone, refused := total(l.Alone), total(l.Refused)
	if alone+refused == 0 {
		return ""
	}
	var parts []string
	if alone > 0 {
		parts = append(parts, fmt.Sprintf("%s went ahead without its answer, decided by what the hook reads itself (%s)",
			english.Plural(alone, "tool call", ""), byToken(l.Alone)))
	}
	if refused > 0 {
		parts = append(parts, fmt.Sprintf("%s %s refused for want of it (%s)", english.Plural(refused, "tool call", ""), map[bool]string{true: "was", false: "were"}[refused == 1], byToken(l.Refused)))
	}
	return fmt.Sprintf("%s, the last hour: the Engine didn't answer in time: %s", project, strings.Join(parts, ", and "))
}

func total(m map[string]int) int {
	n := 0
	for _, c := range m {
		n += c
	}
	return n
}

// byToken is m as "token n" pairs, the most first, then by token.
func byToken(m map[string]int) string {
	keys := slices.SortedFunc(maps.Keys(m), func(a, b string) int { return cmp.Or(cmp.Compare(m[b], m[a]), cmp.Compare(a, b)) })
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = fmt.Sprintf("%s %d", k, m[k])
	}
	return strings.Join(out, ", ")
}
