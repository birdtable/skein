//go:build cgo

package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/app/capture"
	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// counted is a fleet's facts at the Engine, each question counted. With
// before set it answers a question of where alone itself, as not held, so
// the feed asks for every file's history, as it did.
type counted struct {
	spec.FactRows
	before         bool
	where, history atomic.Int64
}

func (c *counted) FactsHeld(ctx context.Context, project string, id transcriptfact.FileID, read spec.FactRead) (transcriptfact.Held, bool, error) {
	if !read.AsksWhereOnly() {
		c.history.Add(1)
	} else if c.before {
		return transcriptfact.Held{}, false, nil
	} else {
		c.where.Add(1)
	}
	return c.FactRows.FactsHeld(ctx, project, id, read)
}

// Not a test to land: a measurement for one hunt, at a count of 1. It always
// ends red, so the hunt's log prints its lines. A real Engine takes in 1,000
// made-up transcripts of 40 tool calls, and is started again for each line:
// what a guard's question takes at its socket with nothing beside it, beside
// the catch-up as it was, and beside the catch-up as it is.
func TestMeasureTheHookBesideTheCatchUp(t *testing.T) { //nolint:paralleltest // a measurement: nothing runs beside it
	const files, turns = 1_000, 40
	home := testkit.ShortDir(t)
	dir := filepath.Join(home, "tr")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-48 * time.Hour).UTC()
	for i := range files {
		var b strings.Builder
		for n := range turns {
			ts := at.Add(time.Duration(n) * 20 * time.Second).Format(time.RFC3339)
			fmt.Fprintf(&b, `{"sessionId":"s%d","type":"assistant","timestamp":%q,"message":{"id":"m%d-%d","role":"assistant","model":"claude-opus-5-5","content":[{"type":"tool_use","id":"u%d-%d","name":"Bash","input":{"command":"go test ./..."}}],"usage":{"input_tokens":3,"output_tokens":5,"cache_read_input_tokens":80000,"cache_creation_input_tokens":0}}}`+"\n"+
				`{"sessionId":"s%d","type":"user","timestamp":%q,"message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"u%d-%d","content":"ok"}]}}`+"\n",
				i, ts, i, n, i, n, i, ts, i, n)
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("s%d.jsonl", i)), []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	agents := []capture.Agent{{Name: "builder-2", Folders: []string{dir}}}
	up := func() (string, func() int) {
		addr, _, stop := engineAt(t, home)
		if code := ownAcme(t, addr, filepath.Join(home, "skein.toml")); code != http.StatusOK {
			t.Fatalf("own acme: %d", code)
		}
		return addr, stop
	}
	// catchUp is a worker just started that reads until the record holds every transcript
	catchUp := func(rows spec.FactRows) error {
		f := capture.New(context.Background(), capture.Options{Project: "acme", Rows: rows, Reader: transcript.Reader{}, Machine: "box",
			Bound: func() time.Duration { return time.Minute }, Now: time.Now})
		var said []string
		for end := time.Now().Add(4 * time.Minute); time.Now().Before(end); {
			said = f.Round(context.Background(), agents)
			if p := f.Progress(); p.Taken == files && p.Of == files {
				return nil
			}
		}
		return fmt.Errorf("not every transcript was taken in: %+v, %q", f.Progress(), said)
	}
	var out []string
	say := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }

	addr, stop := up()
	began := time.Now()
	if err := catchUp(engineclient.New(addr, engineclient.Dial{})); err != nil {
		t.Fatal(err)
	}
	say("filled: %d transcripts of %d calls in %s", files, turns, time.Since(began).Round(time.Millisecond))
	stop()

	payload := base64.StdEncoding.EncodeToString([]byte(`{"hook_event_name":"PreToolUse","session_id":"s-1","tool_name":"AskUserQuestion","tool_input":{}}`))
	asks := 0
	for _, m := range []struct {
		name         string
		idle, before bool
	}{{"idle", true, false}, {"before", false, true}, {"after", false, false}} {
		addr, stop := up()
		rows := &counted{FactRows: engineclient.New(addr, engineclient.Dial{}), before: m.before}
		done := make(chan error, 1)
		began := time.Now()
		go func() {
			if m.idle {
				time.Sleep(10 * time.Second)
				done <- nil
				return
			}
			done <- catchUp(rows)
		}()
		var took []time.Duration
		err := errors.New("running")
		for running := true; running; {
			select {
			case err = <-done:
				running = false
			default:
				asks++
				asked := time.Now()
				code, body := post(t, addr, spec.HookAskPath, fmt.Sprintf(
					`{"contract":%d,"id":"q%d","runtime":"claude","event":"PreToolUse","guard":"ask","caller":{"project":"acme","agent":"builder-2","launch_contract":"2"},"payload":%q,"started":%q}`,
					spec.DoorVersion, asks, payload, time.Now().UTC().Format(time.RFC3339Nano)))
				if code != http.StatusOK {
					t.Fatalf("the question: %d %s", code, body)
				}
				took = append(took, time.Since(asked))
				time.Sleep(10 * time.Millisecond)
			}
		}
		if err != nil {
			t.Fatal(err)
		}
		slices.Sort(took)
		say("%s: %s, asked for %d histories and %d times where alone; a guard's question, %d of them: p50 %s, p99 %s", m.name,
			time.Since(began).Round(time.Millisecond), rows.history.Load(), rows.where.Load(), len(took), took[len(took)/2], took[len(took)*99/100])
		stop()
	}
	t.Errorf("measured, always red:\n%s", strings.Join(out, "\n"))
}
