package door

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// askedReader is a transcript reader whose ContextOf answers each agent by
// its folder's length, and keeps what it was asked.
type askedReader struct {
	spec.TranscriptReader
	homes []string
	at    time.Time
}

func (r *askedReader) ContextOf(homes []string, q spec.ContextAsk, at time.Time) spec.ContextReading {
	r.homes, r.at = homes, at
	if q.Session == "" {
		return spec.ContextReading{Agent: q.Agent, Unread: "no transcript in its folders"}
	}
	out := spec.ContextReading{Agent: q.Agent, Context: new(len(q.Dir))}
	if q.Mode {
		out.Mode = "acceptEdits"
	}
	if q.LastText {
		out.LastText = "the last word"
	}
	return out
}

// The agents' contexts are read through the wired transcript reader, one an
// agent in the order asked, with the ask's homes and time, for a fleet the
// engine does not own, with the mode and the last text where asked; an
// agent with none is unread, never 0, and with no
// reader wired the read is refused, so the asker says the contexts unread.
//
// What it costs when this fails: status shows no context for a fleet with
// no database, or 0 for one nobody read, or a figure while no reader read
// one.
func TestTheContextsAreReadThroughTheWiredReader(t *testing.T) { //nolint:paralleltest // serial: it wires the build's transcript reader
	h := Handler(&keeper{})
	at := time.Date(2026, 12, 9, 0, 30, 0, 0, time.UTC)
	ask := fmt.Sprintf(`{"contract":%d,"project":"tidy","at":"%s","homes":["/home/a/.claude"],"agents":[{"agent":"hub","dir":"/acme/hub","session":"s1","mode":true,"lastText":true},{"agent":"builder","dir":"/acme/builder"}]}`,
		spec.DoorVersion, at.Format(time.RFC3339))

	restore := spec.RegisterTranscripts(nil)
	if code, body := call(t, h, http.MethodPost, spec.EngineContextsPath, ask); code != http.StatusInternalServerError || !strings.Contains(body, "the transcript reader") {
		t.Errorf("with no reader wired: %d %s, want it refused", code, body)
	}
	restore()

	rd := &askedReader{}
	t.Cleanup(spec.RegisterTranscripts(rd))
	code, body := call(t, h, http.MethodPost, spec.EngineContextsPath, ask)
	if code != http.StatusOK {
		t.Fatalf("the read: %d %s", code, body)
	}
	var got spec.EngineContextRows
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if got.Contract != spec.DoorVersion || len(got.Contexts) != 2 {
		t.Fatalf("answer %+v", got)
	}
	if hub := got.Contexts[0]; hub.Agent != "hub" || hub.Context == nil || *hub.Context != len("/acme/hub") || hub.Mode != "acceptEdits" || hub.LastText != "the last word" {
		t.Errorf("hub: %+v", hub)
	}
	if b := got.Contexts[1]; b.Agent != "builder" || b.Context != nil || b.Unread == "" || b.Mode != "" || strings.Contains(body, `"context":0`) {
		t.Errorf("builder, with no transcript: %+v in %s", b, body)
	}
	if len(rd.homes) != 1 || rd.homes[0] != "/home/a/.claude" || !rd.at.Equal(at) {
		t.Errorf("the reader was asked under %v at %v", rd.homes, rd.at)
	}
}
