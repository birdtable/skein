package cmd

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	appcapture "github.com/birdtable/skein/internal/app/capture"
	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/factfake"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// factsOf is the facts of the database that is a fleet's now.
type factsOf struct {
	atomic.Pointer[factfake.FactRows]
}

func (f *factsOf) FactsHeld(ctx context.Context, project string, id transcriptfact.FileID, read spec.FactRead) (transcriptfact.Held, bool, error) {
	return f.Load().FactsHeld(ctx, project, id, read)
}

func (f *factsOf) PutFacts(ctx context.Context, project string, notes []spec.FactNote, sweeps []spec.FactSweep) (spec.FactRound, error) {
	return f.Load().PutFacts(ctx, project, notes, sweeps)
}

// A fleet's worker told its database was restored, or to read the whole
// fleet again, reads its transcripts afresh in its next round, and the round
// hears of it as it did. Told of one table's move, it reads none again.
//
// What it costs when this fails: a finished session's facts, gone with the
// database a restore replaced, never come back while the worker runs.
func TestAWorkerToldOfARestoreReadsItsTranscriptsAfresh(t *testing.T) {
	t.Parallel()
	rd, err := spec.WiredTranscripts()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		told spec.Moved
		puts bool
	}{{spec.Moved{What: spec.MovedReplaced}, true}, {spec.Moved{}, true}, {spec.Moved{Table: spec.MovedBindings}, false}} {
		dir, rows, restored := isolate.TempDir(t), &factsOf{}, &factfake.FactRows{}
		rows.Store(&factfake.FactRows{})
		line := `{"sessionId":"s1","type":"assistant","timestamp":"2026-12-09T06:00:00Z","message":{"id":"m1","role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":7,"output_tokens":5}}}` + "\n"
		if err := os.WriteFile(filepath.Join(dir, "s1.jsonl"), []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
		feed := appcapture.New(t.Context(), appcapture.Options{Project: "acme", Rows: rows, Reader: rd, Machine: "box", After: time.Hour,
			Bound: func() time.Duration { return time.Hour }, Now: time.Now})
		agents := []appcapture.Agent{{Name: "hub", Folders: []string{dir}}}
		var heard []spec.Moved
		hear := feedHeard(feed, func(m spec.Moved) { heard = append(heard, m) })
		if lines := feed.Round(t.Context(), agents); len(lines) != 0 {
			t.Fatal(lines)
		}
		rows.Store(restored)
		hear(c.told)
		if lines := feed.Round(t.Context(), agents); len(lines) != 0 {
			t.Fatal(lines)
		}
		if again := len(restored.Puts) > 0; again != c.puts || len(heard) != 1 {
			t.Errorf("told %+v: read afresh %v, want %v; the round heard %d words", c.told, again, c.puts, len(heard))
		}
	}
}
