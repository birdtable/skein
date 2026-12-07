package door

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// An agent's state and its sign of life reach the writer of the fleet the
// message names, and each committed write answers done with the contract
// version; the state is the row as sent, and a wake left out is none.
//
// What it costs when this fails: the Host's word on an agent never reaches
// the fleet's database, so nothing knows it runs.
func TestARowAndASignOfLifeReachTheFleetsWriter(t *testing.T) {
	t.Parallel()
	k := &keeper{}
	h := Handler(k)
	c := spec.ContractVersion
	done := fmt.Sprintf(`{"contract":%d}`, c)
	put := fmt.Sprintf(`{"contract":%d,"project":"acme","agent":"builder-2","machine":"box","state":"running",`+
		`"session":"s-1","launcher":"tmux","since":"2026-12-07T06:00:00Z","seen":"2026-12-07T06:00:00Z"}`, c)
	if code, body := call(t, h, http.MethodPost, AgentStatePath, put); code != http.StatusOK || strings.TrimSpace(body) != done {
		t.Fatalf("put: %d %s", code, body)
	}
	at := time.Date(2026, 12, 7, 6, 0, 0, 0, time.UTC)
	want := spec.AgentState{Project: "acme", Agent: "builder-2", Machine: "box", State: spec.AgentRunning, Session: "s-1",
		Launcher: "tmux", Since: at, Seen: at}
	if got := k.rows.put["builder-2"]; got != want {
		t.Errorf("the row put is %+v, want %+v", got, want)
	}
	seen := fmt.Sprintf(`{"contract":%d,"project":"acme","machine":"box","agent":"builder-2","at":"2026-12-07T06:05:00Z"}`, c)
	if code, body := call(t, h, http.MethodPost, SeenPath, seen); code != http.StatusOK || strings.TrimSpace(body) != done {
		t.Fatalf("seen: %d %s", code, body)
	}
	if want := []string{"acme box builder-2 2026-12-07T06:05:00Z"}; !slices.Equal(k.rows.seen, want) {
		t.Errorf("the signs of life are %q, want %q", k.rows.seen, want)
	}
}

// A sign of life of an agent with no row on its machine, and a write to a
// fleet the engine does not own, answer 404 with why; a request of another
// contract is refused before the keeper is reached.
//
// What it costs when this fails: a Host takes a sign of life of an agent
// nobody recorded for a write, and never puts its row.
func TestAWriteWithNoRowOrNoFleetIsRefused(t *testing.T) {
	t.Parallel()
	c := spec.ContractVersion
	for name, tc := range map[string]struct {
		path, body string
		status     int
		says       string
		reached    bool
	}{
		"an agent with no row": {SeenPath, fmt.Sprintf(`{"contract":%d,"project":"acme","machine":"box","agent":"hub","at":"2026-12-07T06:05:00Z"}`, c),
			http.StatusNotFound, spec.ErrNoAgentState.Error(), true},
		"a fleet not owned": {AgentStatePath, fmt.Sprintf(`{"contract":%d,"project":"tidy","agent":"hub","machine":"box","state":"running",`+
			`"launcher":"tmux","since":"2026-12-07T06:00:00Z","seen":"2026-12-07T06:00:00Z"}`, c), http.StatusNotFound, `"tidy" is not owned`, true},
		"a state of another contract": {AgentStatePath, fmt.Sprintf(`{"contract":%d,"project":"acme"}`, c+1),
			http.StatusConflict, reasons.ContractMismatch(strconv.Itoa(c+1), strconv.Itoa(c)), false},
		"a sign of life of another contract": {SeenPath, fmt.Sprintf(`{"contract":%d,"project":"acme"}`, c+1),
			http.StatusConflict, reasons.ContractMismatch(strconv.Itoa(c+1), strconv.Itoa(c)), false},
		"a GET of a sign of life": {SeenPath, "", http.StatusMethodNotAllowed, "", false},
	} {
		k := &keeper{}
		method := http.MethodPost
		if tc.body == "" {
			method = http.MethodGet
		}
		code, body := call(t, Handler(k), method, tc.path, tc.body)
		if code != tc.status || (k.calls > 0) != tc.reached {
			t.Errorf("%s: %d %s, the keeper reached %d times; want %d", name, code, body, k.calls, tc.status)
			continue
		}
		if tc.says == "" {
			continue
		}
		var r spec.EngineRefusal
		if err := json.Unmarshal([]byte(body), &r); err != nil || r.Contract != c || !strings.Contains(r.Error, tc.says) {
			t.Errorf("%s: %s (%v), want contract %d and %q", name, body, err, c, tc.says)
		}
	}
}
