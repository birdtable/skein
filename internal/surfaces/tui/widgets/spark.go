package widgets

import (
	"math"
	"strings"

	"github.com/birdtable/go-console/ui"
)

// ticks are the eight heights a value is drawn at, lowest first.
const ticks = "▁▂▃▄▅▆▇█"

// Spark is the last width values as a sparkline, each a block of eight heights from zero
// to the largest value shown. An unread value (NaN) is a gap, never the lowest block,
// which would read as 0. No Charm package draws one.
func Spark(l Look, values []float64, width int) string {
	if width <= 0 {
		return ""
	}
	if len(values) > width {
		values = values[len(values)-width:]
	}
	top := 0.0
	for _, v := range values {
		if !math.IsNaN(v) {
			top = math.Max(top, v)
		}
	}
	heights := []rune(ticks)
	var b strings.Builder
	for _, v := range values {
		switch {
		case math.IsNaN(v):
			b.WriteRune(' ')
		case top <= 0:
			b.WriteRune(heights[0])
		default:
			i := int(math.Round(math.Max(0, v) / top * float64(len(heights)-1)))
			b.WriteRune(heights[i])
		}
	}
	return l.out(l.style(ui.ToneAction).Render(b.String()))
}
