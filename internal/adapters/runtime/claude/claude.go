// Package claude is the Claude Code runtime: its command
// lines, its records and its flags, and nothing of any launcher's. The flags
// are claude --help's at 2.1.304, read on 2026-10-20.
package claude

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/read"
	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// binary is Claude Code's program, the one place skein names it.
const binary = "claude"

// Claude is runtime #1.
type Claude struct {
	// Run runs the calls that read (exec.go). nil is Exec, which refuses
	// every call but --version and agents --json.
	Run Runner
	// Homes are the config homes whose sessions Sessions lists and whose
	// trust Trust gives. nil is the one CLAUDE_CONFIG_DIR names, or the
	// default (for Sessions).
	Homes []Home
	// UserHome is the person's home folder, the default home's parent, as
	// skein read it at its start: "" names no default home.
	UserHome string
	// Alive is List's alive: proc.Alive, or nil to keep every unlisted record.
	Alive spec.Liveness
	// Git reads the root of the repository whose trust Trust gives. nil
	// trusts nothing, and Trust says so.
	Git spec.Git
	// Transcripts is the cache Tokens reads through, with a checkpoint
	// store behind it where the caller has one. nil reads each file whole.
	Transcripts spec.TranscriptCache
}

func (c *Claude) runner() Runner {
	if c.Run == nil {
		return Exec
	}
	return c.Run
}

// Name is "claude".
func (*Claude) Name() string { return binary }

// Register registers Claude's capabilities beyond the port on l under its
// name: the settings file, the MCP definitions, the session list, the setup
// environment, the stand-down words, and its homes, their trust
// and its openers. cmd/skein's wire_claude.go calls it, with home the
// person's home folder it read.
func Register(l *spec.Launchers, home string) error {
	c := &Claude{UserHome: home}
	return l.AddRuntime(binary, spec.RuntimeCaps{Settings: c, MCP: c, Sessions: c, Env: c, StandDown: c, Floor: floorCaps{}, Homes: homeCaps{}, Trust: homeCaps{}, Open: homeCaps{}, Maker: examiner{}, Doctor: examiner{}, Plugin: Plugin{}, StartContext: startContext{}})
}

// Caps is what Claude can do, by name: its hooks can be told to fail closed, it says
// waiting, keeps a live record, messages across sessions, takes Remote Control and a minted
// session id, the six it declared as flags, and rewrites a tool's output through PostToolUse;
// a check of any other says Claude lacks it.
func (*Claude) Caps() spec.CapabilitySet {
	return spec.CapabilitySet{
		spec.CapGuardClosed:   true, // a hook can be told to block when it fails: onFailure
		spec.CapWaiting:       true, // says "waiting on you"
		spec.CapStatus:        true, // a live record per session, and claude agents --json
		spec.CapMessaging:     true, // cross-session messages
		spec.CapAttach:        true, // Remote Control
		spec.CapSessionID:     true, // takes the session id skein mints
		spec.CapOutputRewrite: true, // PostToolUse's updatedToolOutput and updatedMCPToolOutput
	}
}

// version is the version token claude --version prints, whole: a suffix
// ("2.1.312-rc.1", "2.1.312.5") stays on it, so a version that is not exactly
// one that was read is never taken for it.
var version = regexp.MustCompile(`\d+\.\d+\.\d+[0-9A-Za-z.+-]*`)

// Detect is claude --version.
func (c *Claude) Detect(ctx context.Context) (spec.Info, error) {
	out, err := c.runner()(ctx, Call{Args: []string{"--version"}})
	if err != nil {
		return spec.Info{}, fmt.Errorf("could not ask claude its version: %w", err)
	}
	v := version.FindString(cut(string(out), 200))
	if v == "" {
		return spec.Info{}, fmt.Errorf("claude --version said %q, which holds no version", strings.TrimSpace(cut(string(out), 200)))
	}
	e, err := environ.From(ctx)
	if err != nil {
		return spec.Info{}, err
	}
	path, _ := program(e) //nolint:errcheck // it ran just now; a path not found again is shown as none
	return spec.Info{Path: path, Version: v}, nil
}

// uuid is what --session-id takes.
var uuid = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// IsSessionID is whether s is a session id as Claude names a transcript.
func IsSessionID(s string) bool { return uuid.MatchString(s) }

// flags are the parts a start and a resume share. The optional-value flags
// are written in the = form, so neither takes the next word as its value.
func flags(s spec.StartSpec) []string {
	var argv []string
	if s.Name != "" {
		argv = append(argv, "--name="+s.Name)
	}
	if s.Model != "" {
		argv = append(argv, "--model", s.Model)
	}
	if s.Effort != "" {
		argv = append(argv, "--effort", s.Effort)
	}
	if s.Context > 0 {
		argv = append(argv, "--autocompact", strconv.Itoa(s.Context))
	}
	if s.RemoteControl {
		name := s.Name
		switch {
		case s.Project != "" && s.Agent != "":
			name = spec.RemoteName(s.Project, s.Agent)
		case name == "":
			name = s.Agent
		}
		argv = append(argv, "--remote-control="+name)
	}
	if s.Chrome != nil {
		argv = append(argv, map[bool]string{true: "--chrome", false: "--no-chrome"}[*s.Chrome])
	}
	if s.Mode != "" {
		argv = append(argv, "--permission-mode", s.Mode)
	}
	for _, d := range s.AddDirs {
		argv = append(argv, "--add-dir", d)
	}
	if s.PluginDir != "" {
		argv = append(argv, "--plugin-dir", s.PluginDir)
	}
	for _, p := range s.Plugins {
		argv = append(argv, "--plugin-dir", p)
	}
	if s.MCPConfig != "" {
		argv = append(argv, "--mcp-config", s.MCPConfig)
		if !s.MCPBeside {
			argv = append(argv, "--strict-mcp-config")
		}
	}
	if s.Settings != "" {
		argv = append(argv, "--settings", s.Settings)
	}
	return argv
}

// Bypass is the mode with no permission prompts. skein passes it like any
// other: deny rules and skein's PreToolUse guards still hold in it.
const Bypass = "bypassPermissions"

// Start is claude with the minted session id, the agent's flags, and the
// prompt last, after --, so a prompt that starts with a dash is a prompt.
func (*Claude) Start(s spec.StartSpec) (spec.Command, error) {
	if !uuid.MatchString(s.SessionID) {
		return spec.Command{}, fmt.Errorf("%s: session id %q is not a UUID, which --session-id needs", s.Agent, s.SessionID)
	}
	argv := append([]string{binary, flagSessionID, s.SessionID}, flags(s)...)
	if prompt := oneLine(s.Prompt + " " + s.Wake); prompt != "" {
		argv = append(argv, "--", prompt)
	}
	return command(argv, s)
}

// Resume is claude --resume on the session the binding names, with the
// notes it was woken for as its prompt and no other. A ref with a
// transcript resumes it by that absolute path, which finds the
// conversation in any config home and from any folder.
func (*Claude) Resume(ref spec.SessionRef, s spec.StartSpec) (spec.Command, error) {
	if ref.ID == "" {
		return spec.Command{}, fmt.Errorf("%s has no Claude session id to resume", s.Agent)
	}
	target := ref.ID
	if ref.Transcript != "" {
		if !filepath.IsAbs(ref.Transcript) {
			return spec.Command{}, fmt.Errorf("%s: transcript %q is not an absolute path, which --resume needs", s.Agent, ref.Transcript)
		}
		target = ref.Transcript
	}
	argv := append([]string{binary, flagResume, target}, flags(s)...)
	if wake := oneLine(s.Wake); wake != "" {
		argv = append(argv, "--", wake)
	}
	c, err := command(argv, s)
	if err == nil && s.PastAccountDialog {
		c.Env[AccountDialogVar] = "1"
	}
	return c, err
}

// AccountDialogVar is Claude's own switch that keeps its "This session
// belongs to another account" dialog shut (changelog, 2.1.339): a resume
// with account_dialog = resume carries it, so no dialog stands between the
// session and its brief. A Claude before 2.1.339 has no such dialog, and
// reads no such variable.
const AccountDialogVar = "CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG"

// command is argv in the agent's folder with its environment. An agent with
// a temp folder of its own gets every name a program reads it by,
// and a folder TempEnv refuses stops the start, by name.
func command(argv []string, s spec.StartSpec) (spec.Command, error) {
	env := spec.Env(s)
	if s.Tmp != "" {
		temp, err := proc.TempEnv(s.Tmp)
		if err != nil {
			return spec.Command{}, fmt.Errorf("%s: its temp folder: %w", s.Agent, err)
		}
		for _, kv := range temp {
			k, v, _ := strings.Cut(kv, "=")
			env[k] = v
		}
	}
	return spec.Command{Argv: argv, Dir: s.Dir, Env: env, Flags: FlagNames(argv)}, nil
}

// StandDown is spec.ErrNotBuilt.
func (*Claude) StandDown(context.Context, spec.SessionRef, string) error {
	return fmt.Errorf("the stand-down request: %w", spec.ErrNotBuilt)
}

// Sessions are every session of c's homes, from Claude's own list first
// and its records after (List). It is an error only when no home could be
// read at all.
func (c *Claude) Sessions(ctx context.Context) ([]spec.SessionRead, error) {
	homes := c.Homes
	if homes == nil {
		e, err := environ.From(ctx)
		if err != nil {
			return nil, err
		}
		h, err := envHome(e, c.UserHome)
		if err != nil {
			return nil, err
		}
		homes = []Home{h}
	}
	l := List(ctx, c.runner(), c.Alive, homes)
	if len(l.Reads) == 0 && len(l.Unread) > 0 && unreadAll(l.Unread, homes) {
		return nil, fmt.Errorf("no config home could be read: %s", strings.Join(l.Unread, "; "))
	}
	return l.Reads, nil
}

// Records is the record files of one sessions folder, alone: the fallback a
// runtime with no list of its own would use, and a source like any other.
type Records struct{ Dir string }

// Name is spec.SourceRecord, "record".
func (Records) Name() string { return spec.SourceRecord }

// Sessions are the records in r.Dir.
func (r Records) Sessions(context.Context) ([]spec.SessionRead, error) { return read.Records(r.Dir) }

// unreadAll is whether every home has both its sources in unread.
func unreadAll(unread []string, homes []Home) bool {
	for _, h := range homes {
		n := 0
		for _, u := range unread {
			if strings.HasPrefix(u, h.Label+": ") {
				n++
			}
		}
		if n < 2 {
			return false
		}
	}
	return true
}

// EnvHome is the home this process's environment names: CLAUDE_CONFIG_DIR,
// or <home>/.claude, the default. home is the person's home folder as skein read it at its start;
// "" with CLAUDE_CONFIG_DIR unset names no home, an error.
func EnvHome(home string) (Home, error) {
	e, err := environ.Own()
	if err != nil {
		return Home{}, err
	}
	return envHome(e, home)
}

// envHome is EnvHome in the environment e.
func envHome(e environ.Env, home string) (Home, error) {
	if d := e.Get(ConfigDirVar); d != "" {
		return Home{Label: DefaultLabel, Dir: filepath.Clean(d)}, nil
	}
	if home == "" {
		return Home{}, errNoUserHome
	}
	return Home{Label: DefaultLabel, Dir: filepath.Join(home, ".claude"), Default: true}, nil
}

// errNoUserHome is the default home asked for with no home folder read.
var errNoUserHome = errors.New("the person's home folder is not known, where Claude's default config home is")

// DefaultLabel is the default home's label.
const DefaultLabel = spec.DefaultLabel

func cut(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
