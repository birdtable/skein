package report

import (
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The report lists each recipient's notices over the span, delivered and
// failed, by their last send or try, and the notices to the operator not
// getting through under Needs you; a row outside the span, or held, is not
// counted.
//
// What it costs when this fails: the morning report says a lead was told
// when the notice never left, or the operator learns their notices fail
// only by noticing the silence.
func TestTheReportListsEachRecipientsNoticesAndTheOperatorsFailures(t *testing.T) {
	t.Parallel()
	since, now := at(1, 0), at(8, 0)
	sent := func(to string, h int) spec.Notice {
		return spec.Notice{To: to, State: spec.NoticeSent, Sent: at(h, 0)}
	}
	failed := func(to string, h int) spec.Notice {
		return spec.Notice{To: to, State: spec.NoticeFailed, Tried: at(h, 0), Err: spec.NoticeNoChannel, Due: at(h+1, 0)}
	}
	rows := []spec.Notice{
		sent("hub", 2), sent("hub", 3), failed("hub", 4),
		sent(spec.NoticeToOperator, 2), failed(spec.NoticeToOperator, 5), failed(spec.NoticeToOperator, 6),
		sent("hub", 0),
		{To: "hub", State: spec.NoticeHeld, Due: at(7, 0)},
	}
	r := Build(Inputs{Project: "acme", Since: since, Now: now, Questions: Questions{Notices: rows}})
	want := []Told{{To: "hub", Delivered: 2, Failed: 1}, {To: spec.NoticeToOperator, Delivered: 1, Failed: 2}}
	if !slices.Equal(r.Told, want) {
		t.Errorf("told = %+v, want %+v", r.Told, want)
	}
	if len(r.NeedsYou) != 1 || r.NeedsYou[0].Kind != NoticesNeed || !strings.HasPrefix(r.NeedsYou[0].What, spec.NoticesHeadline+": 2 since 05:00") {
		t.Errorf("needs you = %+v, want the operator's two failing notices", r.NeedsYou)
	}
	md := Markdown(r)
	for _, line := range []string{"## Notices sent", "- hub: 2 delivered, 1 failed", "- operator: 1 delivered, 2 failed", spec.NoticesHeadline} {
		if !strings.Contains(md, line) {
			t.Errorf("markdown lacks %q:\n%s", line, md)
		}
	}
	if r := Build(Inputs{Project: "acme", Since: since, Now: now}); len(r.Told) != 0 || strings.Contains(Markdown(r), "## Notices sent") {
		t.Errorf("no rows: told %+v; want no section", r.Told)
	}
}
