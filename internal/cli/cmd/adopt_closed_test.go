package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/kernel/ending"
)

// adopt --closed finds a session that ended by its transcript in the
// config homes, refuses an id Claude's list names or that two files hold,
// warns of a transcript Claude would read whole into memory, and binds the
// agent with the file's path.
//
// What it costs when this fails: a live conversation is bound to a second
// agent, or a 400 MB resume runs the machine out of memory unwarned.
func TestAdoptClosedFindsATranscriptAndRefusesALiveOne(t *testing.T) {
	roster, _, _ := homes(t, map[string]string{"live": "<out>"}, nil)
	const closed = "0a1b2c3d-1111-4111-8111-111111111111"
	live := "00000001-1111-4111-8111-111111111111"
	file := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "-gone", closed+".jsonl")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dryRun(t, true)
	adopt := func(id string) (string, int) {
		return capture(t, func() int { return Adopt(AdoptOptions{File: roster, Session: id, As: "poc", Closed: true}) })
	}

	if out, code := adopt(live); code != ending.Code(ending.Refused) || !strings.Contains(out, "is not closed") {
		t.Errorf("a live session: exit %d:\n%s", code, out)
	}
	if out, code := adopt("poc"); code != ending.Code(ending.Usage) || !strings.Contains(out, "full id") {
		t.Errorf("a name: exit %d:\n%s", code, out)
	}
	if out, code := adopt("0a1b2c3d-2222-4222-8222-222222222222"); code != ending.Code(ending.Usage) || !strings.Contains(out, "no transcript") {
		t.Errorf("no transcript: exit %d:\n%s", code, out)
	}
	out, code := adopt(closed)
	if code != 0 || !strings.Contains(out, "claude --resume "+file) || !strings.Contains(out, "the transcript is 3 B") {
		t.Fatalf("a closed session: exit %d:\n%s", code, out)
	}
	if strings.Contains(out, "dir =") || strings.Contains(out, "outside the project") {
		t.Errorf("a closed session was given the folder it ran in:\n%s", out)
	}

	if err := os.Truncate(file, BigTranscript+1); err != nil {
		t.Fatal(err)
	}
	if out, code := adopt(closed); code != 0 || !strings.Contains(out, "over 50 MiB") {
		t.Errorf("a big transcript: exit %d:\n%s", code, out)
	}

	dup := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "-copy", closed+".jsonl")
	if err := os.MkdirAll(filepath.Dir(dup), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dup, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, code := adopt(closed); code != ending.Code(ending.Usage) || !strings.Contains(out, "2 transcripts") {
		t.Errorf("a copy: exit %d:\n%s", code, out)
	}
	if err := os.Remove(dup); err != nil {
		t.Fatal(err)
	}

	con.SetDryRun(false)
	if out, code := adopt(closed); code != 0 {
		t.Fatalf("apply: exit %d:\n%s", code, out)
	}
	b, err := bound.Read(t.Context(), envDirs(t), "tidy", "poc")
	if err != nil || b.SessionID != closed || b.Transcript != file || b.Source != bound.SourceAdoptClosed || b.PID != nil {
		t.Errorf("the binding: %+v %v", b, err)
	}
}
