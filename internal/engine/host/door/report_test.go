package door

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// sentReader is a transcript reader holding one file, whose messages' text
// is read again from the file, except the one whose key is "gone".
type sentReader struct {
	spec.TranscriptReader
	file *spec.TranscriptFile
}

type sentCache struct{ r sentReader }

func (c sentCache) Read(path string) (*spec.TranscriptFile, error) {
	if path != c.r.file.Path {
		return nil, errors.New("open " + path + ": no such file or directory")
	}
	return c.r.file, nil
}

func (sentCache) Parsed() int64 { return 0 }

func (r sentReader) NewCache(spec.TranscriptStore) spec.TranscriptCache { return sentCache{r} }

func (sentReader) SentText(_ *spec.TranscriptFile, s spec.TranscriptSent) (string, bool) {
	return "read again: " + s.Key, s.Key != "gone"
}

// The door reads each session's messages sent in the span from its
// transcript, with their text, and names what it could not read: a message
// whose line no longer gives its text is counted, and a transcript that is
// not there is the session's reason. A message outside the span is left out.
//
// What it costs when this fails: a verdict the report should read is
// dropped silently, or one from before the night is read as tonight's.
func TestTheDoorReadsEachSessionsSentMessages(t *testing.T) {
	t.Parallel()
	from := time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC)
	to := from.Add(12 * time.Hour)
	f := &spec.TranscriptFile{Path: "/x/s1.jsonl", Sent: []spec.TranscriptSent{
		{At: from.Add(-time.Minute), To: "hub", Key: "before"},
		{At: from.Add(time.Hour), To: "hub", Key: "k1"},
		{At: from.Add(2 * time.Hour), To: "e2e", Key: "gone"},
	}}
	rd := sentReader{file: f}
	got, why := sentOf(rd, "/x/s1.jsonl", from, to)
	want := []spec.ReportSent{{To: "hub", At: from.Add(time.Hour), Text: "read again: k1"}}
	if !reflect.DeepEqual(got, want) || why != "1 message could not be read again" {
		t.Errorf("sentOf = %+v, %q; want %+v and one message unread", got, why, want)
	}
	got, why = sentOf(rd, "/x/gone.jsonl", from, to)
	if len(got) != 0 || why != "open /x/gone.jsonl: no such file or directory" {
		t.Errorf("a transcript that is not there: %+v, %q", got, why)
	}
}
