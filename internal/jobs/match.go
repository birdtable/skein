package jobs

// Which commands need a slot, and what the hook tells an agent that runs
// one bare. The patterns are Claude's permission-rule form,
// Bash(npm test *), as machine.toml's [jobs.<name>] commands give them.

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/birdtable/go-shell/shell"

	"github.com/birdtable/skein/internal/domain/gate"
	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/machine"
)

// DefaultFirst are the kinds whose runs go ahead of every other waiting
// for a slot, when a job names none: E2E, the proof of record.
var DefaultFirst = []string{"e2e"}

// FirstOf is the agents and kinds whose runs go ahead in j's queue: its
// own first, or DefaultFirst when it names none. An empty first is none.
func FirstOf(j machine.Job) []string {
	if j.First == nil {
		return DefaultFirst
	}
	return j.First
}

// Priority is a waiter's place: 1 for an agent or kind the job names in
// first (DefaultFirst when it names none), 0 for everyone else. The queue
// is the machine's, so it is the same from every project.
func Priority(j machine.Job, agent, kind string) int {
	first := FirstOf(j)
	if (agent != "" && slices.Contains(first, agent)) || (kind != "" && slices.Contains(first, kind)) {
		return 1
	}
	return 0
}

// Order is the rule j's queue keeps, as skein job prints it: its
// first, from any project, then whoever asked first, across every project,
// since a slot is the machine's.
func Order(j machine.Job) string {
	first := FirstOf(j)
	if len(first) == 0 {
		return "whoever asked first, across every project"
	}
	return strings.Join(first, ", ") + " first, from any project; then whoever asked first, across every project"
}

// Why is where h waits in j's queue, and why: ahead, for an agent or kind
// in its first; in arrival order otherwise, naming what it is not, or that
// skein does not know what it is (a person's shell, a run skein did not
// start, whose SKEIN_AGENT and SKEIN_KIND are not set).
func Why(j machine.Job, h Holder) string {
	first := FirstOf(j)
	switch {
	case h.Priority > 0:
		who := h.Kind
		if h.Agent != "" && slices.Contains(first, h.Agent) {
			who = h.Agent
		}
		return "goes first: " + who + " is in this job's first"
	case len(first) == 0:
		return "waits in the order asked"
	case h.Agent == "" && h.Kind == "":
		return "waits in the order asked: skein does not know its agent or kind (no SKEIN_AGENT or SKEIN_KIND), so it is not in this job's first (" + strings.Join(first, ", ") + ")"
	}
	what := h.Kind
	if what == "" {
		what = h.Agent
	}
	return "waits in the order asked: " + what + " is not in this job's first (" + strings.Join(first, ", ") + ")"
}

// Match is the job a Bash command needs, the most constrained one where
// its parts need more than one (Matched), and false for none. A command
// that is already a skein job wrapper needs nothing more.
func Match(jobs map[string]machine.Job, command string) (string, bool) {
	name, _, ok := Matched(jobs, command)
	return name, ok
}

// Matched is Match and the part of the command that needed the job: of
// every job the chain needs (Needs), the one with the fewest slots, then
// the first part's, not the first part's alone nor the first
// name's.
func Matched(jobs map[string]machine.Job, command string) (name, part string, ok bool) {
	needs := Needs(jobs, command)
	if len(needs) == 0 {
		return "", "", false
	}
	best := needs[0]
	for _, n := range needs[1:] {
		if jobs[n.Job].Slots < jobs[best.Job].Slots {
			best = n
		}
	}
	return best.Job, best.Part, true
}

// A Need is one part of a command and the job it needs. Unread is why the
// command could not be read, for a Part matched as text. Unseen is a Part
// that is a shell reading a script the hook can't see.
type Need struct {
	Job, Part, Unread string
	Unseen            bool
}

// Needs is every job a Bash command needs, a part at a time, in the order
// of its parts. The command is read as a shell reads it
// (gate.Commands, the splitter every Bash rule skein checks shares): each
// simple command of a chain, with its leading VAR=value and wrappers set
// aside, is matched alone by Rule, anchored at its program, so a gate after
// `cd x;` or `FOO=1` is held as the runtime's own rules would hold it, and a
// command named only inside a quoted argument is not. A part that is itself a skein job
// wrapper needs nothing more here: Outside holds what it carries. A part
// two jobs match needs the one with fewer slots, then the first by name. A
// shell reading a script that can't be seen (unseenShell) needs a slot too
// (anyJob). A
// command that can't be read is matched as one string, without the bodies
// of its heredocs (withoutHeredocs).
func Needs(jobs map[string]machine.Job, command string) []Need {
	cmd := strings.TrimSpace(command)
	names := make([]string, 0, len(jobs))
	for n := range jobs {
		names = append(names, n)
	}
	slices.Sort(names)
	find := func(words []string) (string, bool) { return fewest(jobs, names, words) }
	parts, err := gate.Commands(cmd)
	if err != nil {
		if wrapped(cmd) || ownsSlot(strings.Fields(cmd)) {
			return nil
		}
		text := withoutHeredocs(cmd)
		if n, ok := find([]string{text}); ok {
			return []Need{{Job: n, Part: matchedLine(text, find), Unread: err.Error()}}
		}
		return nil
	}
	var needs []Need
	looked := lookups(cmd)
	for _, w := range parts {
		c := strings.Join(w, " ")
		if wrapped(c) || ownsSlot(w) {
			continue
		}
		if n, ok := find(w); ok {
			needs = append(needs, Need{Job: n, Part: c})
			continue
		}
		if !unseenShell(w) {
			continue
		}
		if len(w) == 1 && looked[w[0]] > 0 {
			looked[w[0]]--
			continue
		}
		if n, ok := anyJob(jobs, names, w); ok {
			needs = append(needs, Need{Job: n, Part: c, Unseen: true})
		}
	}
	return needs
}

// fewest is the job of jobs, read in the order of names, whose rule holds
// words and which has the fewest slots, the first by name on a tie; false
// where no job's rule holds them.
func fewest(jobs map[string]machine.Job, names, words []string) (string, bool) {
	got := ""
	for _, n := range names {
		if excepted(jobs[n], words) || (got != "" && jobs[n].Slots >= jobs[got].Slots) {
			continue
		}
		for _, p := range jobs[n].Commands {
			if Holds(p, words) {
				got = n
				break
			}
		}
	}
	return got, got != ""
}

// Outside is the first part of argv, a skein job name's command, that
// needs a job whose slots are not name's: its own, or its pool's.
// Run under name, it would ride in a slot of another job, as a heavy-test
// run did in a check slot. A shell whose script can't be seen is let
// through: it already holds a slot. argv is read as the shell would run it: sh -c's
// script, or its words.
func Outside(jobs map[string]machine.Job, name string, argv []string) (Need, bool) {
	j, ok := jobs[name]
	if !ok {
		return Need{}, false
	}
	for _, n := range Needs(jobs, script(argv)) {
		if !n.Unseen && jobs[n.Job].Queue(n.Job) != j.Queue(name) {
			return n, true
		}
	}
	return Need{}, false
}

// script is argv as one line a shell reads: a shell's -c script as it is,
// or each word quoted by go-shell's shell.Quote; a word no line
// carries leaves the words as they are, for the match alone.
func script(argv []string) string {
	if name, args := gate.Shell(argv); name != "" && len(args) == 2 && args[0] == "-c" {
		return args[1]
	}
	line, err := shell.Quote(shell.POSIX, argv)
	if err != nil {
		return strings.Join(argv, " ")
	}
	return line
}

// carried is the first part of command that is a skein job wrapper whose
// command needs another job's slots (Outside): the wrapper's name, and the
// part and job it carries.
func carried(jobs map[string]machine.Job, command string) (string, Need, bool) {
	parts, err := gate.Commands(strings.TrimSpace(command))
	if err != nil {
		return "", Need{}, false
	}
	for _, w := range parts {
		dash := slices.Index(w, "--") // after the name, and any flag of skein job's own
		if !wrapped(strings.Join(w, " ")) || dash < 3 || dash == len(w)-1 {
			continue
		}
		if n, ok := Outside(jobs, w[2], w[dash+1:]); ok {
			return w[2], n, true
		}
	}
	return "", Need{}, false
}

// excepted is whether one of j's except patterns matches the command
// words: j takes no slot for it, whatever its commands match.
func excepted(j machine.Job, words []string) bool {
	for _, p := range j.Except {
		if Rule(p, words) {
			return true
		}
	}
	return false
}

// SelfTaking are the make goals whose own recipe takes the machine's slot
// through skein job (the Makefile's $(CHECKJOB)). Wrapped in skein job, one
// holds a slot while its gates wait behind it for another, and two wrapped
// at once hold both, each waiting on the other. A repo test holds
// the list to the Makefile.
func SelfTaking() []string {
	return []string{"check", "check-all", "verify", "release", "release-mac"}
}

// SlotFree are the make goals that take no slot at all (the operator's
// budgets): a branch push's check-fast runs in seconds, and a job's
// commands that match it ask no wrapper. A repo test holds that none runs
// $(CHECKJOB).
func SlotFree() []string {
	return []string{"check-fast"}
}

// makeArg are make's flags that take the next word as their value.
var makeArg = []string{"-C", "-f", "-I", "-o", "-W", "--directory", "--file", "--include-dir", "--old-file", "--new-file", "--what-if"}

// TaskSelfTaking is SelfTaking for skein's Taskfile, which replaces the
// Makefile: pre-push (the hook's), check, verify and release-mac take
// the check slot, and heavy-test where they need it, themselves. With
// TaskSlotFree and TaskHeavyTaking, a test of the gate's holds each to a
// Taskfile task.
func TaskSelfTaking() []string { return []string{"pre-push", "check", "verify", "release-mac"} }

// TaskSlotFree is SlotFree for the Taskfile: pre-commit takes no slot.
func TaskSlotFree() []string { return []string{"pre-commit"} }

// TaskHeavyTaking is HeavyTaking for the Taskfile: the members that take
// heavy-test themselves when no caller holds it. None does since the browser
// members left; the hold is the tiers' (held).
func TaskHeavyTaking() []string { return nil }

// taskArg are go-task's flags that take the next word as their value.
func taskArg() []string {
	return []string{"-d", "--dir", "-t", "--taskfile", "-o", "--output", "-C", "--concurrency", "-I", "--interval", "--sort"}
}

// taskWords is what follows go-task's name in a run of it, task ... or go
// tool [-modfile <f>] task ..., and false for any other command.
func taskWords(words []string) ([]string, bool) {
	if len(words) == 0 {
		return nil, false
	}
	if filepath.Base(words[0]) == "task" {
		return words[1:], true
	}
	if filepath.Base(words[0]) != "go" {
		return nil, false
	}
	i := 1
	if i+1 < len(words) && words[i] == "-C" {
		i += 2
	}
	if i >= len(words) || words[i] != "tool" {
		return nil, false
	}
	for i++; i < len(words); i++ {
		switch w := words[i]; {
		case w == "task":
			return words[i+1:], true
		case w == "-modfile":
			i++
		case !strings.HasPrefix(w, "-"):
			return nil, false
		}
	}
	return nil, false
}

// taskGoal is a run of go-task with a task in goals.
func taskGoal(words, goals []string) bool {
	rest, ok := taskWords(words)
	if !ok {
		return false
	}
	for i := 0; i < len(rest); i++ {
		switch w := rest[i]; {
		case slices.Contains(taskArg(), w):
			i++
		case strings.HasPrefix(w, "-"), strings.Contains(w, "="):
		case slices.Contains(goals, w):
			return true
		}
	}
	return false
}

// takesOwn is a make run with a goal in SelfTaking or SlotFree, or a go-task
// run with one in TaskSelfTaking or TaskSlotFree: it takes its slot itself,
// or needs none, so it needs no wrapper and must not have one.
func takesOwn(words []string) bool {
	if taskGoal(words, TaskSelfTaking()) || taskGoal(words, TaskSlotFree()) {
		return true
	}
	if len(words) == 0 || filepath.Base(words[0]) != "make" {
		return false
	}
	for i := 1; i < len(words); i++ {
		switch w := words[i]; {
		case slices.Contains(makeArg, w):
			i++
		case strings.HasPrefix(w, "-"), strings.Contains(w, "="):
		case slices.Contains(SelfTaking(), w), slices.Contains(SlotFree(), w):
			return true
		}
	}
	return false
}

// wrapsOwn is the first part of command that runs a SelfTaking make goal
// inside skein job, "" for none: the wrapper's slot is the one its gates
// then wait behind.
func wrapsOwn(command string) string {
	parts, err := gate.Commands(strings.TrimSpace(command))
	if err != nil {
		return ""
	}
	for _, w := range parts {
		if !wrapped(strings.Join(w, " ")) {
			continue
		}
		i := slices.Index(w, "--")
		if i < 0 {
			continue
		}
		nested, err := gate.Commands(script(w[i+1:]))
		if err != nil {
			continue
		}
		for _, n := range nested {
			if ownsSlot(n) {
				return strings.Join(n, " ")
			}
		}
	}
	return ""
}

// wrapped is a command that already runs through skein job.
func wrapped(cmd string) bool {
	f := strings.Fields(cmd)
	return len(f) >= 2 && (f[0] == "skein" || strings.HasSuffix(f[0], "/skein")) && f[1] == jobWord
}

// jobWord is skein job's name on its command line.
const jobWord = "job"

// Wrapper is the line an agent runs instead of command: skein job, each
// need's own, in front of each part of needs, in the agent's own line, so a
// cd, a VAR=value, a redirect and a quoted word stay as written and the job
// gets the environment they make (HoldJob passes it whole). No shell's -c
// carries it: the runtime asks a person about sh -c even in bypass mode
// . A line that can't be read, that does not hold a part's start
// once, or whose answer jobs would hold again, is said in words.
func Wrapper(jobs map[string]machine.Job, skein, command string, needs []Need) string {
	line, ok := wrapLine(jobs, skein, command, needs)
	if !ok {
		return inWords(skein, needs[0])
	}
	return line
}

// wrapLine is Wrapper's line, and false where it says the answer in words.
// A line feed is shown as written, so a heredoc before the part is kept;
// each line is held to shell.Shown, which refuses any line feed.
func wrapLine(jobs map[string]machine.Job, skein, command string, needs []Need) (string, bool) {
	cmd := strings.TrimSpace(command)
	type at struct {
		i    int
		head string
	}
	ins := make([]at, 0, len(needs))
	_, unread := gate.Commands(cmd)
	for _, n := range needs {
		head, err := shell.Quote(shell.POSIX, []string{skein, jobWord, n.Job, "--"})
		i, ok := partAt(cmd, n.Part)
		if unread != nil || err != nil || !ok || !shownLines(cmd) {
			return "", false
		}
		ins = append(ins, at{i, head + " "})
	}
	slices.SortFunc(ins, func(a, b at) int { return a.i - b.i })
	var b strings.Builder
	last := 0
	for _, x := range ins {
		b.WriteString(cmd[last:x.i] + x.head)
		last = x.i
	}
	line := b.String() + cmd[last:]
	if len(needs) == 0 || len(Needs(jobs, line)) > 0 {
		return "", false
	}
	return line, true
}

// shownLines is whether each of cmd's lines shows as written.
func shownLines(cmd string) bool {
	for l := range strings.SplitSeq(cmd, "\n") {
		if !shell.Shown(l) {
			return false
		}
	}
	return true
}

// inWords is the answer for a line Wrapper can't write: n's part under its
// own skein job, as a command of its own.
func inWords(skein string, n Need) string {
	return form(skein, n) + ", as a command of its own, or the line in a script that runs under it (a shell's -c would ask a person)"
}

// form is n's part as it runs under its own skein job.
func form(skein string, n Need) string {
	head, err := shell.Quote(shell.POSIX, []string{skein, jobWord, n.Job, "--"})
	if err != nil {
		head = strings.Join([]string{skein, jobWord, n.Job, "--"}, " ")
	}
	return head + " " + n.Part
}

// runAs is a deny's way out for cmd: the whole line with each part wrapped,
// or, where cmd runs over several lines (a heredoc written before a test,
// say), each part's own form alone, so the caller changes only that part
// and sends every other line as it wrote it, its heredoc too.
func runAs(jobs map[string]machine.Job, skein, cmd string, needs []Need) string {
	if _, ok := wrapLine(jobs, skein, cmd, needs); !ok || !strings.Contains(strings.TrimSpace(cmd), "\n") {
		return "Run it as: " + Wrapper(jobs, skein, cmd, needs)
	}
	forms := make([]string, len(needs))
	for i, n := range needs {
		forms[i] = form(skein, n)
	}
	which := "that part"
	if len(needs) > 1 {
		which = "those parts"
	}
	return "Send the command again with only " + which + " changed, to: " + strings.Join(forms, "; ") + ". Every other line stays as written"
}

// partAt is where part, one simple command's words joined by a space,
// starts in cmd: the longest run of its leading words that cmd holds once
// as written, after the line's start, a blank or an operator, never inside
// a quote, and before a blank, an operator, a quote or the line's end. A
// quoted word ends the run, and the words after it are left as cmd has
// them.
func partAt(cmd, part string) (int, bool) {
	const start, edge = " \t\n;&|(", " \t\n;&|()<>'\"`"
	words := strings.Fields(part)
	for k := len(words); k > 0; k-- {
		lead := strings.Join(words[:k], " ")
		found, at := 0, 0
		for i := 0; i+len(lead) <= len(cmd); i++ {
			end := i + len(lead)
			if cmd[i:end] == lead && (i == 0 || strings.ContainsRune(start, rune(cmd[i-1]))) &&
				(end == len(cmd) || strings.ContainsRune(edge, rune(cmd[end]))) {
				found, at = found+1, i
			}
		}
		if found == 1 {
			return at, true
		}
		if found > 1 {
			return 0, false
		}
	}
	return 0, false
}

// A ToolUse is the part of Claude's PreToolUse payload the hook reads.
type ToolUse struct {
	ToolName  string `json:"tool_name"`
	ToolInput struct {
		Command string `json:"command"`
	} `json:"tool_input"`
}

// Decide is the hook's answer for a Bash call: a deny that names the
// wrapper, and who holds the slot now, for a command a job needs; nothing
// for any other. It denies rather than rewrites: an
// updatedInput is honoured with "allow", which would approve a command
// the agent's own rules may not, and "ask" waits for a person. The
// rewrite waits for a decision of the operator's.
func Decide(jobs map[string]machine.Job, in ToolUse, skein string, held func(name string) []Holder) ([]byte, bool) {
	if in.ToolName != "Bash" {
		return nil, false
	}
	if part := wrapsOwn(in.ToolInput.Command); part != "" {
		return deny(fmt.Sprintf("skein: %s takes the machine's slot itself. Run it bare, without skein job: wrapped, it holds a slot while its gates wait behind it for another", part))
	}
	if name, n, ok := carried(jobs, in.ToolInput.Command); ok {
		return deny(fmt.Sprintf("skein: %s needs %s, and skein job %s holds %s. Run it under its own wrapper: %s",
			n.Part, slotOf(jobs, n.Job), name, slotOf(jobs, name), Wrapper(jobs, skein, n.Part, []Need{n})))
	}
	needs := Needs(jobs, in.ToolInput.Command)
	if len(queues(jobs, needs)) > 1 {
		each := make([]string, len(needs))
		for i, n := range needs {
			each[i] = fmt.Sprintf("%s needs %s", n.Part, slotOf(jobs, n.Job))
		}
		return deny("skein: " + strings.Join(each, "; ") + ". One wrapper holds one job's slot: run each part under its own skein job. " + runAs(jobs, skein, in.ToolInput.Command, needs))
	}
	name, part, ok := Matched(jobs, in.ToolInput.Command)
	if !ok {
		return nil, false
	}
	why := fmt.Sprintf("skein: %s needs %s. %s. %s", part, slotOf(jobs, name), outlasts, runAs(jobs, skein, in.ToolInput.Command, needs))
	if n := needs[0]; n.Unread != "" {
		why = fmt.Sprintf("skein: this line can't be read as a shell line (%s), so its text is matched, and this in it is held for %s: %s. If the line runs that, run it under %s job %s, as a command of its own; if it only names it, rewrite what can't be read",
			n.Unread, slotOf(jobs, n.Job), n.Part, skein, n.Job)
	}
	if i := slices.IndexFunc(needs, func(n Need) bool { return n.Unseen && n.Part == part }); i >= 0 {
		why = fmt.Sprintf("skein: %s reads its script where the hook can't see it (a pipe, a file or the terminal), so it may run anything and is held for %s. %s. A script given with -c or as a heredoc is read instead",
			part, slotOf(jobs, name), runAs(jobs, skein, in.ToolInput.Command, needs))
	}
	if held != nil {
		if hs := held(name); len(hs) > 0 {
			who := make([]string, len(hs))
			for i, h := range hs {
				who[i] = fmt.Sprintf("%s since %s", h.Who(), clock.HM(h.Since))
			}
			why += ". Run that way it is queued, not refused, at no token cost, and starts by itself when the slot frees: held now by " + strings.Join(who, ", ")
		}
	}
	return deny(why)
}

// outlasts is the deny's word for a run its tool call would cut: 53 gates
// ended at Claude Code's 600 s in one night, each run again for a verdict.
const outlasts = "A run that may outlast this call takes --detach after the job's name, and skein job wait <id> reads how it ended"

// slotOf names the slot job name takes as the hook and skein job say it:
// its own, or its pool's.
func slotOf(jobs map[string]machine.Job, name string) string {
	if p := jobs[name].Pool; p != "" {
		return fmt.Sprintf("a slot of the machine's %s pool (machine.toml [pools.%s], job %s)", p, p, name)
	}
	return fmt.Sprintf("the machine's %s slot (machine.toml [jobs.%s])", name, name)
}

// queues are the slots' names the needs wait in, each once.
func queues(jobs map[string]machine.Job, needs []Need) []string {
	var qs []string
	for _, n := range needs {
		if q := jobs[n.Job].Queue(n.Job); !slices.Contains(qs, q) {
			qs = append(qs, q)
		}
	}
	return qs
}

// deny is the hook's PreToolUse deny with why, and false when it can't be
// written.
func deny(why string) ([]byte, bool) {
	out := map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName":            "PreToolUse",
		"permissionDecision":       "deny",
		"permissionDecisionReason": why,
	}}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, false
	}
	return b, true
}

// HeavyTaking are the make goals whose own recipe takes the machine's
// heavy-test slot through skein job (the Makefile's $(HEAVY)), or runs one
// that does. Wrapped in skein job heavy-test, the recipe's own job queues
// behind the wrapper that holds the slot, and waits until a person stops it
// (a drain's proof found it). verify, which runs them, is in
// SelfTaking.
func HeavyTaking() []string {
	return []string{"e2e", "e2e-chromium", "e2e-chromium-run", "smoke", "smoke-run", "parity", "parity-run"}
}

// ownsSlot is a make or go-task run that needs no wrapper and must not have
// one: a goal in SelfTaking (takesOwn) or in HeavyTaking, or their Task lists.
func ownsSlot(words []string) bool {
	return takesOwn(words) || makeGoal(words, HeavyTaking()) || taskGoal(words, TaskHeavyTaking())
}

// makeGoal is a make run with a goal in goals.
func makeGoal(words, goals []string) bool {
	if len(words) == 0 || filepath.Base(words[0]) != "make" {
		return false
	}
	for i := 1; i < len(words); i++ {
		switch w := words[i]; {
		case slices.Contains(makeArg, w):
			i++
		case strings.HasPrefix(w, "-"), strings.Contains(w, "="):
		case slices.Contains(goals, w):
			return true
		}
	}
	return false
}
