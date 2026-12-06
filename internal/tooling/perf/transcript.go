package perf

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"time"
)

// transcript writes agent a's fake transcript, s.Lines lines of a turn each:
// a user line, then an assistant call, alternating, in Claude's record shape
// as far as a counted bound needs it. It says how many lines it wrote.
func transcript(b *strings.Builder, r *rand.Rand, a int, s Spec) int {
	session := fmt.Sprintf("00000000-0000-4000-8000-%012d", a)
	for l := range s.Lines {
		at := Epoch().Add(time.Duration(l) * time.Minute).Format(time.RFC3339)
		if l%2 == 0 {
			fmt.Fprintf(b, "{\"type\":\"user\",\"sessionId\":%q,\"timestamp\":%q,\"message\":{\"role\":\"user\",\"content\":\"turn %d\"}}\n", session, at, l)
			continue
		}
		fmt.Fprintf(b, "{\"type\":\"assistant\",\"sessionId\":%q,\"timestamp\":%q,\"message\":{\"role\":\"assistant\",\"content\":\"call %d\",\"usage\":{\"input_tokens\":%d,\"output_tokens\":%d}}}\n",
			session, at, l, 100+r.IntN(900), 10+r.IntN(90))
	}
	return s.Lines
}
