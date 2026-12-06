package standin

import "github.com/birdtable/go-testkit/fake"

// holdArg is the first argument of a stand-in started only to be left
// running: claude's "left" mode starts one, and it holds the stream it was
// given until it ends. No call of the program stood in for begins with it.
const holdArg = "--standin-hold"

// Steps is what a stand-in placed under name does: the hold, where it was
// started as one, else the handler for name.
func Steps(name string) []fake.Step {
	return []fake.Step{
		fake.When(holdArg+" *", fake.Custom("hold", "")),
		fake.Custom(name, ""),
	}
}
