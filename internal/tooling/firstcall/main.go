// Command firstcall is scripts/firstcall's fleet (#298): a made-up project,
// acme, whose transcripts have the shape of a live fleet's, for timing a
// view's first call on one machine against another build's. Its defaults are
// one machine's on 2026-10-25: 129 files, the largest at their sizes, about
// 33,000 calls and 8,542 SendMessage sends, all written in the last hours.
//
//	firstcall -out DIR [-part 0.02] [-seed 1] [-scale 1]
//
// DIR gets skein.toml, the agents' folders under home/ and a Claude config
// home under claude/. The same flags write the same bytes, so -part F writes
// the first F of each file, and a later run with -part 1 appends the rest to
// the same files: an index made over the part has its stats from then, as an
// index first made on a quiet morning does.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
)

// The agents, and the turn: one call and its result, about the live mean of
// bytes per call.
var agents = []string{"hub", "lead", "e2e", "designer", "clerk", "builder-1", "builder-2", "builder-3",
	"builder-4", "builder-5", "builder-6", "builder-7", "builder-8"}

const turnBytes = 26_000

// sizes are the files' sizes in bytes and whether each is a subagent's: the
// twelve largest as they were, the rest drawn as the rest were.
func sizes(r *rand.Rand, scale float64) (out []int64, sub []bool) {
	add := func(n int64, s bool) { out, sub = append(out, int64(float64(n)*scale)), append(sub, s) }
	for _, mb := range []int64{257, 100, 50, 44, 30, 21, 19, 17, 17, 17, 17, 16} {
		add(mb<<20, false)
	}
	draw := func(n int, lo, hi float64, subs int) {
		for i := range n {
			add(int64(math.Exp(lo+r.Float64()*(hi-lo))), i < subs)
		}
	}
	draw(8, math.Log(10<<20), math.Log(16<<20), 0)
	draw(24, math.Log(1<<20), math.Log(10<<20), 8)
	draw(80, math.Log(100<<10), math.Log(1<<20), 27)
	draw(5, math.Log(20<<10), math.Log(100<<10), 0)
	return out, sub
}

// A file is one transcript: its session, its agent, its turns' times, and
// the sends it makes and takes, by turn.
type file struct {
	path, session, agent, sub, cwd string
	size                           int64
	from, to                       time.Time
	turns                          int
	sends                          map[int][]send
	takes                          map[int][]send
}

type send struct {
	id, from, to string
}

func (f *file) at(turn int) time.Time {
	if f.turns < 2 || turn >= f.turns-1 {
		return f.to
	}
	return f.from.Add(time.Duration(int64(f.to.Sub(f.from)) * int64(turn) / int64(f.turns-1)))
}

// turnAt is the first turn at or after t.
func (f *file) turnAt(t time.Time) int {
	if !t.After(f.from) {
		return 0
	}
	n := int(int64(t.Sub(f.from)) * int64(f.turns-1) / max(1, int64(f.to.Sub(f.from))))
	for n < f.turns-1 && f.at(n).Before(t) {
		n++
	}
	return n
}

func main() {
	out := flag.String("out", "", "the folder to write the fleet into")
	part := flag.Float64("part", 1, "the share of each file to write, 0 to 1")
	seed := flag.Uint64("seed", 1, "the seed: one seed, one fleet")
	scale := flag.Float64("scale", 1, "every size times this: 0.1 for a quick run")
	nsends := flag.Int("sends", 8542, "SendMessage sends across the fleet")
	at := flag.String("now", "", "the last file's last line, RFC 3339; now by default, and fixed after the first run")
	flag.Parse()
	if *out == "" || *part <= 0 || *part > 1 || *scale <= 0 {
		fmt.Fprintln(os.Stderr, "firstcall -out DIR [-part F] [-seed N] [-scale S] [-sends N]")
		os.Exit(2)
	}
	n, err := write(*out, *part, *seed, *scale, *nsends, *at)
	if err != nil {
		fmt.Fprintln(os.Stderr, "firstcall:", err)
		os.Exit(1)
	}
	fmt.Printf("firstcall: 129 files, %d MB, %d sends, under %s\n", n>>20, *nsends, *out)
}

// write writes the fleet, and is its transcripts' bytes.
func write(out string, part float64, seed uint64, scale float64, nsends int, at string) (int64, error) {
	out, err := filepath.Abs(out)
	if err != nil {
		return 0, err
	}
	now, err := pinned(out, at)
	if err != nil {
		return 0, err
	}
	r := rand.New(rand.NewPCG(seed, 2026)) //nolint:gosec // a made-up fleet: one seed, one fleet
	files := plan(r, out, now, scale, nsends)
	if err := roster(out); err != nil {
		return 0, err
	}
	var bytes int64
	for _, f := range files {
		n, err := f.write(part)
		if err != nil {
			return 0, err
		}
		bytes += n
	}
	return bytes, nil
}

// pinned is the fleet's now: written once in DIR, so a second run appends
// to the same lines.
func pinned(out, at string) (time.Time, error) {
	p := filepath.Join(out, "now")
	if b, err := os.ReadFile(p); err == nil { //nolint:gosec // the fleet's own file
		return time.Parse(time.RFC3339, strings.TrimSpace(string(b)))
	}
	now := time.Now().UTC().Truncate(time.Second)
	if at != "" {
		t, err := time.Parse(time.RFC3339, at)
		if err != nil {
			return time.Time{}, err
		}
		now = t
	}
	if err := os.MkdirAll(out, 0o750); err != nil {
		return time.Time{}, err
	}
	return now, os.WriteFile(p, []byte(now.Format(time.RFC3339)+"\n"), 0o600)
}

func roster(out string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 16\nhome = %q\n", filepath.Join(out, "home"))
	for i, a := range agents {
		role := "builder"
		if i == 0 {
			role = "orchestrator"
		}
		fmt.Fprintf(&b, "\n[[agent]]\nname = %q\nrole = %q\nrepo = \"acme/shop\"\nworktree = %q\nidle_timeout = \"never\"\n", a, role, a)
		if i > 0 {
			b.WriteString("reports_to = \"hub\"\n")
		}
	}
	for _, a := range agents {
		if err := os.MkdirAll(filepath.Join(out, "home", "agents", a), 0o750); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(out, "skein.toml"), []byte(b.String()), 0o600)
}

// plan lays the files out: the largest are the hub's and the leads', a
// subagent's is under a session of its agent, and each file ends in the
// last hours, the longest begun days before.
func plan(r *rand.Rand, out string, now time.Time, scale float64, nsends int) []*file {
	sz, sub := sizes(r, scale)
	claude := filepath.Join(out, "claude")
	var files, mains []*file
	for i, n := range sz {
		f := &file{agent: agents[i%len(agents)], size: n, sends: map[int][]send{}, takes: map[int][]send{}}
		f.session = uuid(r)
		f.to = now.Add(-time.Duration(i) * 97 * time.Second)
		f.from = f.to.Add(-time.Duration(float64(n)/float64(1<<20)*20) * time.Minute)
		f.turns = max(2, int(n/turnBytes))
		f.cwd = filepath.Join(out, "home", "agents", f.agent)
		dir := transcript.Dir(claude, f.cwd)
		if sub[i] && len(mains) > 0 {
			p := mains[r.IntN(len(mains))]
			f.agent, f.session, f.sub = p.agent, p.session, fmt.Sprintf("a%016x", r.Uint64())
			f.cwd = p.cwd
			dir = transcript.Dir(claude, f.cwd)
			f.path = filepath.Join(dir, p.session, "subagents", "agent-"+f.sub+".jsonl")
		} else {
			f.path = filepath.Join(dir, f.session+".jsonl")
			mains = append(mains, f)
		}
		files = append(files, f)
	}
	// each send is a turn of a main file, weighted by its turns, to another
	// agent's main file that runs then, taken at its first turn after
	var weight []int
	for _, f := range mains {
		weight = append(weight, f.turns)
	}
	total := 0
	for _, w := range weight {
		total += w
	}
	for k := range nsends {
		pick := r.IntN(total)
		var f *file
		for i, w := range weight {
			if pick < w {
				f = mains[i]
				break
			}
			pick -= w
		}
		turn := r.IntN(f.turns)
		t := f.at(turn)
		var to *file
		for _, c := range mains {
			if c.agent != f.agent && !c.from.After(t) && !c.to.Before(t) && (to == nil || r.IntN(2) == 0) {
				to = c
			}
		}
		s := send{id: fmt.Sprintf("m-%d", k), from: f.agent, to: agents[r.IntN(len(agents))]}
		if to != nil {
			s.to = to.agent
			to.takes[to.turnAt(t)] = append(to.takes[to.turnAt(t)], s)
		}
		f.sends[turn] = append(f.sends[turn], s)
	}
	return files
}

func uuid(r *rand.Rand) string {
	a, b := r.Uint64(), r.Uint64()
	return fmt.Sprintf("%08x-%04x-4%03x-8%03x-%012x", a>>32, a>>16&0xffff, a&0xfff, b>>48&0xfff, b&0xffffffffffff)
}

// write writes f's lines up to part of its size, appending to what a run
// before wrote, and stamps it with its last line's time.
func (f *file) write(part float64) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(f.path), 0o750); err != nil {
		return 0, err
	}
	have := int64(0)
	if info, err := os.Stat(f.path); err == nil {
		have = info.Size()
	}
	want := int64(float64(f.size) * part)
	fh, err := os.OpenFile(f.path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600) //nolint:gosec // the fleet's own file
	if err != nil {
		return 0, err
	}
	w := bufio.NewWriterSize(fh, 1<<20)
	r := rand.New(rand.NewPCG(uint64(len(f.path)), uint64(f.size))) //nolint:gosec // the same bytes on every run
	var pos int64
	last := f.from
	emit := func(line []byte) error {
		n := int64(len(line)) + 1
		if pos >= have {
			if _, err := w.Write(line); err != nil {
				return err
			}
			if err := w.WriteByte('\n'); err != nil {
				return err
			}
		}
		pos += n
		return nil
	}
	for turn := 0; pos < want; turn++ {
		t := f.at(turn)
		last = t
		for _, line := range f.turn(r, turn, t) {
			if err := emit(line); err != nil {
				_ = fh.Close()
				return 0, err
			}
		}
	}
	if err := w.Flush(); err != nil {
		_ = fh.Close()
		return 0, err
	}
	if err := fh.Close(); err != nil {
		return 0, err
	}
	return max(pos, have), os.Chtimes(f.path, last, last)
}

const pad = "abcdefghijklmnopqrstuvwxyz ABCDEFGHIJKLMNOPQRSTUVWXYZ 0123456789 .,;:-_/"

// An entry is one transcript line, as Claude writes the kinds the parser
// reads.
type entry struct {
	SessionID     string      `json:"sessionId"`
	Cwd           string      `json:"cwd"`
	Version       string      `json:"version"`
	GitBranch     string      `json:"gitBranch"`
	IsSidechain   bool        `json:"isSidechain"`
	UserType      string      `json:"userType"`
	AgentID       string      `json:"agentId,omitempty"`
	Type          string      `json:"type"`
	Timestamp     string      `json:"timestamp"`
	UUID          string      `json:"uuid,omitempty"`
	PromptID      string      `json:"promptId,omitempty"`
	IsMeta        bool        `json:"isMeta,omitempty"`
	Origin        *origin     `json:"origin,omitempty"`
	Message       any         `json:"message,omitempty"`
	ToolUseResult *sendResult `json:"toolUseResult,omitempty"`
	Attachment    *attachment `json:"attachment,omitempty"`
	PRNumber      int         `json:"prNumber,omitempty"`
	PRURL         string      `json:"prUrl,omitempty"`
	PRRepository  string      `json:"prRepository,omitempty"`
}

type origin struct {
	Kind     string `json:"kind"`
	From     string `json:"from"`
	Name     string `json:"name"`
	MsgID    string `json:"msg_id"`
	FromMode string `json:"fromMode"`
	Body     string `json:"body"`
}

type text struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type results struct {
	Role    string   `json:"role"`
	Content []result `json:"content"`
}

type result struct {
	Type      string `json:"type"`
	ToolUseID string `json:"tool_use_id"`
	Content   string `json:"content"`
	IsError   bool   `json:"is_error"`
}

type reply struct {
	ID         string `json:"id"`
	Type       string `json:"type"`
	Role       string `json:"role"`
	Model      string `json:"model"`
	Content    []use  `json:"content"`
	StopReason string `json:"stop_reason"`
	Usage      usage  `json:"usage"`
}

type use struct {
	Type  string `json:"type"`
	ID    string `json:"id"`
	Name  string `json:"name"`
	Input any    `json:"input"`
}

type usage struct {
	Input       int `json:"input_tokens"`
	Output      int `json:"output_tokens"`
	CacheRead   int `json:"cache_read_input_tokens"`
	CacheCreate int `json:"cache_creation_input_tokens"`
}

type sendInput struct {
	To      string `json:"to"`
	Message string `json:"message"`
	Summary string `json:"summary"`
}

type sendResult struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	MsgID   string `json:"msg_id"`
}

type toolInput struct {
	Command  string `json:"command"`
	FilePath string `json:"file_path"`
}

type attachment struct {
	Type     string `json:"type"`
	HookName string `json:"hookName"`
	Content  string `json:"content"`
}

// tools are the tools a turn that sends nothing calls, Bash the most.
var tools = strings.Fields("Bash Bash Bash Read Read Edit Write Grep")

// turn is one turn's lines: a prompt now and then, what was taken since,
// the calls, each result but a send's padded to the turn's bytes, and a
// hook's line.
func (f *file) turn(r *rand.Rand, turn int, t time.Time) [][]byte {
	const user = "user"
	line := func(e entry) []byte {
		e.SessionID, e.Cwd, e.Version, e.GitBranch = f.session, f.cwd, "2.1.304", "acme/"+f.agent+"-work"
		e.IsSidechain, e.UserType, e.AgentID = f.sub != "", "external", f.sub
		b, _ := json.Marshal(e) //nolint:errchkjson // strings, numbers and bools
		return b
	}
	ts := func(d time.Duration) string { return t.Add(d).Format("2006-01-02T15:04:05.000Z") }
	prompt := fmt.Sprintf("p-%s-%d", f.session[:8], turn/12)
	var out [][]byte
	if turn%12 == 0 {
		out = append(out, line(entry{Type: user, Timestamp: ts(0), PromptID: prompt,
			Message: text{Role: user, Content: fmt.Sprintf("Carry on with acme/shop#%d.", 40+turn/12)}}))
	}
	for _, s := range f.takes[turn] {
		body := "builder status, " + s.id
		out = append(out, line(entry{Type: user, Timestamp: ts(0), PromptID: prompt, IsMeta: true,
			Origin:  &origin{Kind: "peer", From: "uds:/tmp/acme.sock", Name: s.from, MsgID: s.id, FromMode: "bypass", Body: body},
			Message: text{Role: user, Content: `<cross-session-message from="uds:/tmp/acme.sock" from-name="` + s.from + `">` + body + `</cross-session-message>`}}))
	}
	if turn == f.turns/2 && f.sub == "" {
		n := 100 + r.IntN(300)
		out = append(out, line(entry{Type: "pr-link", Timestamp: ts(0), PRNumber: n, PRURL: fmt.Sprintf("https://example.com/acme/shop/pull/%d", n), PRRepository: "acme/shop"}))
	}
	type call struct {
		tool  string
		input any
		sent  *sendResult
	}
	var calls []call
	for _, s := range f.sends[turn] {
		calls = append(calls, call{"SendMessage", sendInput{To: s.to, Message: "acme/shop status, " + s.id, Summary: "status"}, &sendResult{Success: true, Message: "sent", MsgID: s.id}})
	}
	if len(calls) == 0 {
		calls = append(calls, call{tools[r.IntN(len(tools))], toolInput{Command: "go test ./...", FilePath: "/acme/shop/main.go"}, nil})
	}
	size := turnBytes - 2_000
	for i, c := range calls {
		id := fmt.Sprintf("toolu_%s_%d_%d", f.session[:8], turn, i)
		at := time.Duration(i) * time.Second
		out = append(out, line(entry{Type: "assistant", Timestamp: ts(at), UUID: id,
			Message: reply{ID: fmt.Sprintf("msg_%s_%d_%d", f.session[:8], turn, i), Type: "message", Role: "assistant", Model: "claude-opus-5-5",
				Content: []use{{Type: "tool_use", ID: id, Name: c.tool, Input: c.input}}, StopReason: "tool_use",
				Usage: usage{Input: 3 + r.IntN(40), Output: 40 + r.IntN(400), CacheRead: 20_000 + r.IntN(150_000), CacheCreate: r.IntN(4_000)}}}))
		content := "sent"
		if c.sent == nil {
			b := make([]byte, size/len(calls))
			for j := range b {
				b[j] = pad[r.IntN(len(pad))]
			}
			content = string(b)
		}
		out = append(out, line(entry{Type: user, Timestamp: ts(at + 400*time.Millisecond), PromptID: prompt, ToolUseResult: c.sent,
			Message: results{Role: user, Content: []result{{Type: "tool_result", ToolUseID: id, Content: content}}}}))
	}
	return append(out, line(entry{Type: "attachment", Timestamp: ts(2 * time.Second), Attachment: &attachment{Type: "hook_success", HookName: "PostToolUse"}}))
}
