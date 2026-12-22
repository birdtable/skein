package door

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// asked sends one call as asker, with a body, to h.
func asked(t *testing.T, h http.Handler, path, asker string) {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://engine"+path, http.NoBody)
	if asker != "" {
		r.Header.Set(spec.EngineAskerHeader, asker)
	}
	h.ServeHTTP(httptest.NewRecorder(), r)
}

// The engine-run answer says each route's calls by the command that made
// them: how many in the last minute and in all, the mean time and the
// longest. A call that names no asker is "unnamed", a name that is no
// command's words is too, and a call to no route is no route's.
//
// What it costs when this fails: a person who sees the Engine busy can't
// tell which command is asking it, or for what, and a slow caller looks the
// same as a fast one.
func TestTheEngineRunSaysEachRoutesCallsByAsker(t *testing.T) {
	t.Parallel()
	door := handler(&keeper{}, nil)
	for range 3 {
		asked(t, door, spec.EngineUpPath, "skein status")
	}
	asked(t, door, spec.EngineUpPath, "skein hook claude pretooluse")
	asked(t, door, spec.EngineUpPath, "")
	asked(t, door, spec.EngineUpPath, "send hub \"a note\"")
	asked(t, door, "/no-such-route", "skein status")
	var run spec.EngineOwnRun
	code, out := call(t, door, http.MethodGet, spec.EngineOwnRunPath, "")
	if code != http.StatusOK {
		t.Fatalf("engine-run: %d %s", code, out)
	}
	if err := json.Unmarshal([]byte(out), &run); err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, r := range run.Routes {
		got[r.Route+" | "+r.Asker] = r.CallsMinute
		if r.Calls < r.CallsMinute || r.MaxMS+0.001 < r.MeanMS {
			t.Errorf("%s by %s: %d calls, %d in the last minute, mean %v, longest %v", r.Route, r.Asker, r.Calls, r.CallsMinute, r.MeanMS, r.MaxMS)
		}
	}
	up := "GET " + spec.EngineUpPath + " | "
	want := map[string]int{up + "skein status": 3, up + "skein hook claude pretooluse": 1, up + "unnamed": 2}
	for k, n := range want {
		if got[k] != n {
			t.Errorf("%s: %d calls a minute, want %d (all: %v)", k, got[k], n, got)
		}
	}
	for k := range got {
		if strings.Contains(k, "no-such-route") {
			t.Errorf("a call to no route is counted: %s", k)
		}
	}
	if run.Routes[0].CallsMinute != 3 {
		t.Errorf("the busiest route is not first: %+v", run.Routes[0])
	}
}

// A call counts for the last minute only until the minute is past, and
// stays in the total.
func TestACallLeavesTheLastMinuteAfterAMinute(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 18, 0, 0, 0, time.UTC)
	s := newRouteStats(func() time.Time { return now })
	s.add("GET /x", "skein status", time.Millisecond)
	now = now.Add(30 * time.Second)
	s.add("GET /x", "skein status", 3*time.Millisecond)
	now = now.Add(45 * time.Second)
	r := s.snapshot()
	if len(r) != 1 || r[0].Calls != 2 || r[0].CallsMinute != 1 || r[0].MeanMS != 2 || r[0].MaxMS != 3 {
		t.Errorf("snapshot after 75 s: %+v", r)
	}
}

// A caller that names itself afresh each call fills no memory: past the
// askers one route tells apart, the rest are "other".
func TestAskersOfOneRouteAreBounded(t *testing.T) {
	t.Parallel()
	s := newRouteStats(time.Now)
	for i := range 3 * maxAskers {
		s.add("GET /x", fmt.Sprintf("asker-%d", i), time.Millisecond)
	}
	if n := len(s.snapshot()); n != maxAskers+1 {
		t.Errorf("%d askers told apart, want %d and \"other\"", n, maxAskers)
	}
}

// What a worker says of its fleet, its Go memory, its last rounds and its audits comes
// back in the engine-run answer, in the row of the process with that pid,
// and a process that said none says none.
func TestAWorkersGoMemoryIsInTheEngineRun(t *testing.T) {
	t.Parallel()
	k := &procKeeper{}
	door := handler(k, nil)
	c := spec.DoorVersion
	round := `{"at":"2026-12-14T13:00:00Z","why":"the ledger moved","wall_ms":80,"cpu_ms":12.5,"alloc_bytes":4096,"gc_cpu_ms":1,` +
		`"steps":[{"step":"reading","ms":50}],"ledger_asks":3,"ledger_lines":250}`
	code, out := call(t, door, http.MethodPost, spec.EngineWorkerMemoryPath, fmt.Sprintf(`{"contract":%d,"pid":4242,"fleet":"acme","go_heap_inuse_bytes":1000,"go_sys_bytes":3000,"rounds":[%s],"audit":{"audits":2,"misses":1,"by_event":{"turn.end":1}}}`, c, round))
	if code != http.StatusOK {
		t.Fatalf("worker memory: %d %s", code, out)
	}
	_, out = call(t, door, http.MethodGet, spec.EngineOwnRunPath, "")
	var run spec.EngineOwnRun
	if err := json.Unmarshal([]byte(out), &run); err != nil {
		t.Fatal(err)
	}
	if len(run.Processes) != 3 {
		t.Fatalf("processes: %+v", run.Processes)
	}
	told, silent, engine := run.Processes[1], run.Processes[2], run.Processes[0]
	if told.Fleet != "acme" || told.GoHeapInuse == nil || *told.GoHeapInuse != 1000 || *told.GoSys != 3000 {
		t.Errorf("the worker that told: %+v", told)
	}
	if len(told.Rounds) != 1 || told.Rounds[0].CPUMS == nil || *told.Rounds[0].CPUMS != 12.5 || told.Rounds[0].LedgerLines != 250 || told.Rounds[0].Steps[0].MS != 50 {
		t.Errorf("the worker's rounds: %+v", told.Rounds)
	}
	if told.Audit == nil || told.Audit.Misses != 1 || told.Audit.ByEvent[spec.SpoolTurnEnd] != 1 || silent.Audit != nil {
		t.Errorf("the audits: %+v and %+v, want one miss of the worker that told", told.Audit, silent.Audit)
	}
	if silent.Fleet != "" || silent.GoHeapInuse != nil || silent.GoSys != nil || silent.Rounds != nil {
		t.Errorf("a worker that told nothing has a Go heap: %+v", silent)
	}
	if engine.GoHeapInuse != nil {
		t.Errorf("the Engine's row takes a worker's say: %+v", engine)
	}
}

// procKeeper is a keeper whose run holds the Engine and two workers.
type procKeeper struct{ keeper }

func (*procKeeper) OwnRun(_ context.Context) (spec.EngineOwnRun, error) {
	return spec.EngineOwnRun{Contract: spec.DoorVersion, Processes: []spec.EngineProcess{
		{Role: spec.ProcessEngine, PID: 100},
		{Role: spec.ProcessChild, PID: 4242},
		{Role: spec.ProcessChild, PID: 4343},
	}}, nil
}

// The jobs read carries the hook's p99 from the door table's /hook row, the
// slowest of every hundred calls counted out, and none where the door has
// answered no hook call.
//
// What it costs when this fails: doctor says the hook's p99 is unread on an
// Engine that has answered thousands of hook calls.
func TestTheJobsReadCarriesTheHooksP99FromTheDoorTable(t *testing.T) {
	t.Parallel()
	s := newRouteStats(time.Now)
	mux := http.NewServeMux()
	jobsRoute(mux, &keeper{}, s)
	read := func() *int {
		code, out := call(t, mux, http.MethodGet, spec.EngineJobsPath, "")
		var got spec.EngineJobs
		if code != http.StatusOK || json.Unmarshal([]byte(out), &got) != nil {
			t.Fatalf("jobs read: %d %s", code, out)
		}
		return got.HookP99MS
	}
	if got := read(); got != nil {
		t.Fatalf("p99 %d with no hook call in the table, want unread", *got)
	}
	s.add("GET /other", "skein status", 900*time.Millisecond)
	for i := range 100 {
		s.add("POST "+spec.HookAskPath, "skein hook claude pretooluse", time.Duration(i+1)*time.Millisecond)
	}
	s.add("POST "+spec.HookAskPath, "skein hook claude stop", 2*time.Millisecond)
	if got := read(); got == nil || *got != 99 {
		t.Errorf("hook p99 = %v, want 99 ms from the /hook row alone", got)
	}
}

// Each route's figures by asker carry the median and the 99th percentile of
// its latest calls, the ring of the last sampleKept: a hook route of calls
// taking 1 to 100 ms says 50 and 99, and once 256 calls of 1000 ms follow,
// only those are read.
//
// What it costs when this fails: a tool call's answer is held to its mean,
// which one 11 s call hides among thousands of fast ones, or to calls long
// past, and the gate on its median and p99 reads nothing true.
func TestEachRouteSaysTheMedianAndP99OfItsLatestCalls(t *testing.T) {
	t.Parallel()
	s := newRouteStats(time.Now)
	route := "POST " + spec.HookAskPath
	for i := range 100 {
		s.add(route, "skein hook claude pretooluse", time.Duration(i+1)*time.Millisecond)
	}
	figures := func() spec.EngineRoute {
		rs := s.snapshot()
		if len(rs) != 1 {
			t.Fatalf("%d routes, want the hook's alone: %+v", len(rs), rs)
		}
		return rs[0]
	}
	if r := figures(); r.P50MS != 50 || r.P99MS != 99 || r.MaxMS != 100 {
		t.Errorf("calls of 1 to 100 ms: median %v, p99 %v, longest %v; want 50, 99, 100", r.P50MS, r.P99MS, r.MaxMS)
	}
	for range sampleKept {
		s.add(route, "skein hook claude pretooluse", time.Second)
	}
	if r := figures(); r.P50MS != 1000 || r.P99MS != 1000 {
		t.Errorf("after %d calls of 1000 ms: median %v, p99 %v; want both 1000, from the latest calls alone", sampleKept, r.P50MS, r.P99MS)
	}
}
