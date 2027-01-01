package door

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// longHistory is a job history of these runs, oldest first.
type longHistory struct {
	spec.JobHistory
	runs []spec.JobRun
}

func (h longHistory) JobRuns(_ context.Context, ask spec.JobRunsAsk) ([]spec.JobRun, error) {
	return h.runs[:min(ask.Limit, len(h.runs))], nil
}

// longRuns is n ended runs whose commands are of size characters.
func longRuns(n, size int) []spec.JobRun {
	runs, at := make([]spec.JobRun, n), time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)
	for i := range runs {
		began, ended, exit, peak := at.Add(time.Duration(i)*time.Second), at.Add(time.Duration(i+9)*time.Second), 0, int64(1<<30)
		runs[i] = spec.JobRun{Machine: "box", Job: "tests", StartedAt: began, QueuedAt: began, EndedAt: &ended, Exit: &exit,
			Agent: "builder-2", Command: strings.Repeat("x", size), RSSPeak: &peak}
	}
	return runs
}

// answered is the door's answer to an ask of h's runs, as it is sent.
func answered(t testing.TB, h spec.JobHistory) []byte {
	t.Helper()
	page, err := jobRunPage(t.Context(), h, spec.JobRunsAsk{Machine: "box"})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	answer(w, 200, page)
	return w.Body.Bytes()
}

// A page is what spec.EngineJobRuns says, whether its rows or its bytes end
// it, and says that more follow.
func TestAPageOfJobRunsIsTheDoorsMessage(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name          string
		n, size, want int
	}{
		{"none", 0, 0, 0},
		{"all of them", 3, 10, 3},
		{"as many as a page's rows", jobRunPageRows + 1, 10, jobRunPageRows},
		{"one larger than a page", 2, spec.DoorPageBytes + 1, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			runs := longRuns(c.n, c.size)
			var got spec.EngineJobRuns
			if err := json.Unmarshal(answered(t, longHistory{runs: runs}), &got); err != nil {
				t.Fatal(err)
			}
			want := spec.EngineJobRuns{Contract: spec.DoorVersion, Runs: runs[:c.want], More: c.want < c.n}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("a page of %d runs, more %v, want %d, more %v", len(got.Runs), got.More, c.want, want.More)
			}
		})
	}
}

// A page of job runs is sent as the bytes jobRunPage made, each run marshaled
// once: nothing reads them again, which costs as much as a second marshal and
// is what the encoder does to a json.RawMessage.
func TestAPageOfJobRunsIsSentAsItWasWritten(t *testing.T) {
	t.Parallel()
	w := httptest.NewRecorder()
	answer(w, 200, written("{ not JSON"))
	if got := w.Body.String(); got != "{ not JSON" {
		t.Errorf("sent %q, want the bytes as they were", got)
	}
}

// BenchmarkAPageOfJobRuns is the door's whole answer of 800 runs.
func BenchmarkAPageOfJobRuns(b *testing.B) {
	h := longHistory{runs: longRuns(800, 400)}
	for b.Loop() {
		answered(b, h)
	}
}
