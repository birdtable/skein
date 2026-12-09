package formation

// A Brief is the roster's [brief] table: how skein reads what a start puts
// in an agent's context, which skein hook floor shows by part.
type Brief struct {
	// CharsPerToken is how many bytes of text skein counts as one token when
	// it estimates a part of the start context: 0 for DefaultCharsPerToken.
	CharsPerToken int `toml:"chars_per_token"`
}

// DefaultCharsPerToken is [brief] chars_per_token unset: about four bytes of
// English text to a token.
const DefaultCharsPerToken = 4

// MaxCharsPerToken is the most [brief] chars_per_token may be.
const MaxCharsPerToken = 100

// CharsPerToken is how many bytes of text count as one token.
func (f *Formation) CharsPerToken() int {
	if f == nil || f.Brief == nil || f.Brief.CharsPerToken == 0 {
		return DefaultCharsPerToken
	}
	return f.Brief.CharsPerToken
}
