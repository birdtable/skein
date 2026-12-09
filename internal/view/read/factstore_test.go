package read_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/factfake"
	"github.com/birdtable/skein/internal/view/read"
)

// After a round of the fleet's worker, a status read parses only what the
// transcripts gained since that round: the view resumes each one from the
// worker's record, as the cache's parsed bytes show. The view puts nothing
// in the record.
//
// What it costs when this fails: every status read parses each agent's
// transcript from its start, or a second writer feeds the record beside
// the worker.
func TestAStatusReadAfterARoundParsesOnlyTheGain(t *testing.T) { //nolint:paralleltest // serial: readtest.Config sets the state folder with t.Setenv
	cfg := benchConfig(t, 3, 2)
	rd, err := spec.WiredTranscripts()
	if err != nil {
		t.Fatal(err)
	}
	fr := spec.FactRead{Format: rd.CheckpointVersion(), Steps: rd.MaxSteps(), Messages: rd.MaxMessages()}
	rows := &factfake.FactRows{}

	round := cfg
	feeder := factfake.Feeder{Rows: rows, Fleet: "acme", Machine: "box", Read: fr}
	round.Store = feeder
	if _, err := read.New(round).Snapshot(bg, "acme", time.Time{}); err != nil {
		t.Fatal(err)
	}
	puts := feeder.PutCount()
	if puts == 0 {
		t.Fatal("the worker's round put nothing in the record: the test reads nothing from it")
	}
	gain := grow(t, filepath.Join(cfg.ClaudeDir, "projects", "-bench-home-agents-hub"))

	view := cfg
	view.Store = read.NewFactsStore(rows, func() []string { return []string{"acme"} }, "box", fr)
	r := read.New(view)
	defer r.Close()
	if _, err := r.Snapshot(bg, "acme", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := r.Parsed(); got != gain {
		t.Errorf("a status read after the round parsed %d bytes, want %d, what hub's transcript gained", got, gain)
	}
	if n := feeder.PutCount(); n != puts {
		t.Errorf("the view put in the record: %d puts after the round's %d", n, puts)
	}
}

// grow appends to the newest transcript in dir a copy of its last line,
// and is the bytes it gained.
func grow(t *testing.T, dir string) int64 {
	t.Helper()
	path := newestIn(t, dir)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(bytes.TrimRight(b, "\n"), []byte("\n"))
	last := append(bytes.TrimRight(slices.Clone(lines[len(lines)-1]), "\n"), '\n')
	appendTo(t, path, last)
	return int64(len(last))
}

// newestIn is the newest transcript in dir, by its modified time.
func newestIn(t *testing.T, dir string) string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var path string
	var newest time.Time
	for _, e := range ents {
		fi, err := e.Info()
		if err == nil && filepath.Ext(e.Name()) == ".jsonl" && fi.ModTime().After(newest) {
			path, newest = filepath.Join(dir, e.Name()), fi.ModTime()
		}
	}
	if path == "" {
		t.Fatalf("%s holds no transcript", dir)
	}
	return path
}

// appendTo writes b at the end of the file at path.
func appendTo(t *testing.T, path string, b []byte) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(b); err != nil {
		t.Fatal(err)
	}
}

// A worker round that puts a file's rows after the view resumed it moves
// the record past the view's place, and a status read in the same view
// process still counts each stretch of the file once: the view took the
// record once, at its resume, and parses the rest of the file itself. What
// the file gained after that resume is parsed, never dropped. Every agent
// reads as a view with no record reads the whole file, in the process that
// resumed before the put and in one that resumes after it.
//
// What it costs when this fails: a spend between the record's place and
// the view's is counted twice, or not at all, whenever the worker feeds
// while a view is open.
func TestTheRecordAndTheViewCountEachStretchOnce(t *testing.T) { //nolint:paralleltest // serial: readtest.Config sets the state folder with t.Setenv
	cfg := benchConfig(t, 3, 2)
	rd, err := spec.WiredTranscripts()
	if err != nil {
		t.Fatal(err)
	}
	fr := spec.FactRead{Format: rd.CheckpointVersion(), Steps: rd.MaxSteps(), Messages: rd.MaxMessages()}
	rows := &factfake.FactRows{}
	feeder := factfake.Feeder{Rows: rows, Fleet: "acme", Machine: "box", Read: fr}
	acme := func() []string { return []string{"acme"} }
	snapshot := func(r *read.Reader) map[string]string {
		t.Helper()
		s, err := r.Snapshot(bg, "acme", time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for name, a := range agents(t, s) {
			b, err := json.Marshal(a)
			if err != nil {
				t.Fatal(err)
			}
			out[name] = string(b)
		}
		return out
	}
	round := func() {
		t.Helper()
		c := cfg
		c.Store = feeder
		snapshot(read.New(c))
	}
	withStore := func(s spec.TranscriptStore) *read.Reader {
		c := cfg
		c.Store = s
		r := read.New(c)
		t.Cleanup(r.Close)
		return r
	}

	round()
	open := withStore(read.NewFactsStore(rows, acme, "box", fr))
	before := snapshot(open)
	growWithAnEarlierReply(t, filepath.Join(cfg.ClaudeDir, "projects", "-bench-home-agents-hub"))
	puts := feeder.PutCount()
	round() // the worker puts the gain: the record is now past the open view's place
	if feeder.PutCount() == puts {
		t.Fatal("the worker's second round put nothing: the record never moved past the view")
	}
	whole := snapshot(withStore(nil))
	if before["hub"] == whole["hub"] {
		t.Fatal("what hub's transcript gained changes none of its figures: the test shows nothing")
	}
	for name, want := range whole {
		if got := snapshot(open)[name]; got != want {
			t.Errorf("%s in the view open across the put:\n%s\nwant, as the whole file reads:\n%s", name, got, want)
		}
		if got := snapshot(withStore(read.NewFactsStore(rows, acme, "box", fr)))[name]; got != want {
			t.Errorf("%s in a view resumed after the put:\n%s\nwant, as the whole file reads:\n%s", name, got, want)
		}
	}
}

// growWithAnEarlierReply appends to the newest transcript in dir a new
// reply made from its first line that carries a reply's usage, with a uuid,
// a message id and tool ids of its own, a minute after the file's last line, so the
// file's last reply, and what it spent, change.
func growWithAnEarlierReply(t *testing.T, dir string) {
	t.Helper()
	path := newestIn(t, dir)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimRight(b, "\n"), []byte("\n"))
	var end struct {
		Timestamp time.Time `json:"timestamp"`
	}
	if err := json.Unmarshal(lines[len(lines)-1], &end); err != nil || end.Timestamp.IsZero() {
		t.Fatalf("%s's last line has no time: %v", path, err)
	}
	for _, l := range lines {
		if !bytes.Contains(l, []byte(`"usage"`)) {
			continue
		}
		var line map[string]any
		if err := json.Unmarshal(l, &line); err != nil {
			t.Fatal(err)
		}
		line["uuid"] = "00000000-0000-4000-8000-0000000000aa"
		line["timestamp"] = end.Timestamp.Add(time.Minute).Format(time.RFC3339Nano)
		if m, ok := line["message"].(map[string]any); ok {
			m["id"] = "msg_gained"
			blocks, _ := m["content"].([]any)
			for i, c := range blocks {
				if b, ok := c.(map[string]any); ok && b["id"] != nil {
					b["id"] = fmt.Sprintf("toolu_gained_%d", i)
				}
			}
		}
		out, err := json.Marshal(line)
		if err != nil {
			t.Fatal(err)
		}
		appendTo(t, path, append(out, '\n'))
		return
	}
	t.Fatalf("%s holds no reply with its usage", path)
}
