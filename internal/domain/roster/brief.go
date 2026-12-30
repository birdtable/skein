package roster

import "github.com/birdtable/skein/internal/kernel/spec"

// A Brief is the roster's [brief] table: how skein reads what a start puts
// in an agent's context, which skein agent brief --size shows by part.
type Brief struct {
	// CharsPerToken is how many bytes of text skein counts as one token when
	// it estimates a part of the start context: 0 for DefaultCharsPerToken.
	CharsPerToken int `toml:"chars_per_token"`
	// MaxChars caps the SessionStart brief: 0 for spec.BriefMax, today's
	// cap. Past it the instructions are cut, each cut naming the file a
	// session reads for the rest.
	MaxChars int `toml:"max_chars"`
}

// DefaultCharsPerToken is [brief] chars_per_token unset: about four bytes of
// English text to a token.
const DefaultCharsPerToken = 4

// MaxCharsPerToken is the most [brief] chars_per_token may be.
const MaxCharsPerToken = 100

// MinBriefChars is the least [brief] max_chars may be: room for the brief's
// fixed lines, which a lower cap would cut.
const MinBriefChars = 2_000

// BriefMaxChars is the most characters a start's brief may hold.
func (f *Formation) BriefMaxChars() int {
	if f == nil || f.Brief == nil || f.Brief.MaxChars == 0 {
		return spec.BriefMax
	}
	return f.Brief.MaxChars
}

// CharsPerToken is how many bytes of text count as one token.
func (f *Formation) CharsPerToken() int {
	if f == nil || f.Brief == nil || f.Brief.CharsPerToken == 0 {
		return DefaultCharsPerToken
	}
	return f.Brief.CharsPerToken
}
