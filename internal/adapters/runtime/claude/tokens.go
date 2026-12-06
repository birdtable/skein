package claude

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.TokenCounter = (*Claude)(nil)

// Tokens is what session used, as its transcript says: the usage of every
// API call in its file and in each of its subagents' files, which Claude
// keeps beside it in <session>/subagents. The file is ref.Transcript, or
// the one Find gives for ref.ID in c.Homes. Each is read through
// c.Transcripts, so a second call reads only what was written since.
// Counts are unread where no file is found, or where any one of them does
// not read: a sum with a file left out is never told as the session's.
func (c *Claude) Tokens(_ context.Context, ref spec.SessionRef) spec.Counts {
	path := ref.Transcript
	if path == "" {
		found, _ := Find(c.Homes, ref.ID)
		if len(found) == 0 {
			return spec.Counts{}
		}
		path = found[0].Path
	}
	subs, err := filepath.Glob(filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents", "*.jsonl"))
	if err != nil {
		return spec.Counts{}
	}
	cache := c.Transcripts
	if cache == nil {
		cache = transcript.NewCache()
	}
	var sum spec.TranscriptTokens
	for _, p := range append([]string{path}, subs...) {
		f, err := cache.Read(p)
		if err != nil {
			return spec.Counts{}
		}
		for _, m := range f.Minutes {
			sum.Add(m.Tokens)
		}
	}
	return spec.CountsOf(sum)
}
