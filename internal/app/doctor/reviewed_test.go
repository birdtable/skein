package doctor

import (
	"slices"
	"testing"
)

// TestReviewedLines: off says off, a finding and an unread reading are a
// line each, findings first, and a fleet reviewed throughout is one line
// counting it.
func TestReviewedLines(t *testing.T) {
	t.Parallel()
	builder2 := ReviewedRow{Agent: "builder-2", Version: "0123456789abcdef", Why: "acme/roster#7 has no approver but its author, hub"}
	builder3 := ReviewedRow{Agent: "builder-3", Version: "fedcba9876543210", Why: "the reviews of acme/roster#9 could not be read: HTTP 502"}
	for _, c := range []struct {
		name string
		c    ReviewedCheck
		want []string
	}{
		{"off", ReviewedCheck{Off: true, Checked: 2, Unreviewed: []ReviewedRow{builder2}}, []string{ReviewedOff}},
		{"none", ReviewedCheck{}, []string{"reviewed change: no agent's config to check"}},
		{"one reviewed", ReviewedCheck{Checked: 1}, []string{"reviewed change: 1 config, reviewed by someone other than its author"}},
		{"two reviewed", ReviewedCheck{Checked: 2}, []string{"reviewed change: 2 configs, each reviewed by someone other than its author"}},
		{"finding and unread", ReviewedCheck{Checked: 3, Unread: []ReviewedRow{builder3}, Unreviewed: []ReviewedRow{builder2}}, []string{
			"reviewed change: builder-2's config 0123456789abcdef is unreviewed: acme/roster#7 has no approver but its author, hub",
			"reviewed change: builder-3's config fedcba9876543210 is unread: the reviews of acme/roster#9 could not be read: HTTP 502",
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := ReviewedLines(c.c); !slices.Equal(got, c.want) {
				t.Errorf("ReviewedLines =\n%q\nwant\n%q", got, c.want)
			}
		})
	}
}
