package root

import look "github.com/birdtable/go-console/ui"

// colourEnv is what the environment may say about colour. Colour is for a
// terminal alone, so no variable forces it into a pipe, and NO_COLOR takes
// it off a terminal.
func colourEnv() look.EnvRules {
	r := look.StandardEnv()
	r.ForceColour = ""
	return r
}
