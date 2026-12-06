package widgets

import (
	"math"

	"charm.land/bubbles/v2/progress"
	"github.com/birdtable/go-console/ui"
	"github.com/charmbracelet/x/ansi"
)

// Near is where a gauge turns amber: past it, a reading is near its line. At the line
// itself, 1, it is red. It is the one threshold, for every screen that draws a gauge.
const Near = 0.90

// GaugeTone is a fraction's tone: good up to Near, attention past it, bad at the line.
func GaugeTone(frac float64) ui.Tone {
	switch {
	case frac >= 1:
		return ui.ToneBad
	case frac > Near:
		return ui.ToneAttn
	default:
		return ui.ToneGood
	}
}

// Gauge is frac of a line as a bar width cells wide, its percentage at the end: bubbles'
// progress, drawn at that fraction. An unread fraction (NaN) draws the word unread, never
// an empty bar, which would read as 0.
func Gauge(l Look, frac float64, width int) string {
	if math.IsNaN(frac) {
		return l.out(l.style(ui.ToneMuted).Render(ansi.Truncate("unread", width, "")))
	}
	bar := progress.New(
		progress.WithWidth(width),
		progress.WithFillCharacters('█', '░'),
		progress.WithColors(l.colour(GaugeTone(frac))),
	)
	bar.EmptyColor = l.colour(ui.ToneMuted)
	bar.PercentageStyle = l.style(GaugeTone(frac))
	return l.out(bar.ViewAs(math.Max(0, math.Min(1, frac))))
}
