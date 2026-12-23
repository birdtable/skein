// Package httphook decides whether a session a start makes asks the Engine
// its tool calls over http, at the port machine.toml's [engine] http_hook
// names, and says how the option stands. A session that can't, for any
// reason here, asks by the hook program as every session did before: the
// option is never what keeps a start from starting.
//
// Only a tool call's entries go over http. Each carries onFailure "block",
// so an Engine that is down refuses them (R9); an entry that only records
// has to fail open and keep its line for later, which only a program does.
package httphook

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/birdtable/skein/internal/facts/hooktoken"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ErrOff is the option off: machine.toml names no port.
var ErrOff = errors.New("the http hook is off")

// folderEnd ends the name of a plugin's folder whose tool calls ask over
// http, beside the plugin's own.
const folderEnd = ".http"

// Folder is where the plugin whose tool calls ask over http is, beside the
// plugin at dir.
func Folder(dir string) string { return dir + folderEnd }

// IsFolder is whether dir is such a plugin's folder.
func IsFolder(dir string) bool { return strings.HasSuffix(dir, folderEnd) }

// Plugin is s with its tool calls asked at port.
func Plugin(s spec.PluginSpec, port int) spec.PluginSpec {
	s.HTTP = &spec.PluginHTTP{URL: spec.HookPortURL(port), TokenVar: spec.EnvHookToken}
	return s
}

// An Engine says which process the Engine that answers now is, or why none is
// shown to.
type Engine func() (pid int, err error)

// answered is the port the Engine that answers now said it serves, 0 where it
// serves none. A record another process left is none: an Engine that was
// killed leaves its port, which any program may have taken since.
func answered(state string, engine Engine) (int, error) {
	r, err := hooktoken.Served(state)
	if err != nil || r.Port == 0 {
		return 0, err
	}
	pid, err := engine()
	if err != nil {
		return 0, fmt.Errorf("the Engine that answered at port %d is not shown to be up: %w", r.Port, err)
	}
	if pid != r.PID {
		return 0, nil
	}
	return r.Port, nil
}

// A Start is what a start knows of the session it makes: the port machine.toml
// names, 0 for none; skein's state folder, and which process the Engine that
// answers there is; who the session is; whether it
// runs on another machine; its config home and its folder, and the system it
// runs on, whose settings may rule an http hook out; and the plugin it would
// be given, with who writes it and the runtime's version.
type Start struct {
	Port      int
	State     string
	Engine    Engine
	Caller    spec.HookCaller
	Remote    bool
	Home, Dir string
	System    string
	Plugin    string
	Spec      spec.PluginSpec
	Writer    spec.PluginWriter
	Version   func() (string, error)
}

// Session is the plugin's folder a session of s is given to ask over http,
// and what its settings file's environment carries for it: its token, which
// goes in no other place, since a launcher's command line is every account's
// to read. ErrOff is the option off, and any other error why this session
// asks by the hook program.
func Session(s Start) (folder string, env map[string]string, err error) {
	if s.Port == 0 {
		return "", nil, ErrOff
	}
	if s.Remote {
		return "", nil, errors.New("it runs on another machine, which can't reach this one's port")
	}
	served, err := answered(s.State, s.Engine)
	if err != nil {
		return "", nil, err
	}
	if served != s.Port {
		return "", nil, fmt.Errorf("the Engine doesn't answer at port %d: it reads engine.http_hook as it starts", s.Port)
	}
	version, err := s.Version()
	if err != nil {
		return "", nil, err
	}
	if err := s.Writer.AsksOverHTTP(version, s.System, s.Home, s.Dir); err != nil {
		return "", nil, err
	}
	folder = Folder(s.Plugin)
	files, err := s.Writer.PluginFiles(Plugin(s.Spec, s.Port))
	if err != nil {
		return "", nil, err
	}
	at := s.Writer.HooksFile(folder)
	if have, err := os.ReadFile(at); err != nil || !holds(files, have) { //nolint:gosec // skein's own plugin
		return "", nil, fmt.Errorf("its plugin %s is not there or not this port's: skein fleet init --apply writes it", folder)
	}
	key, err := hooktoken.ReadKey(s.State)
	if err != nil {
		return "", nil, err
	}
	token, err := hooktoken.Mint(key, s.Caller)
	if err != nil {
		return "", nil, err
	}
	return folder, map[string]string{spec.EnvHookToken: token}, nil
}

// holds is whether have is one of files, whole.
func holds(files map[string][]byte, have []byte) bool {
	for _, b := range files {
		if bytes.Equal(b, have) {
			return true
		}
	}
	return false
}

// Words is how the option stands on this machine, for skein engine and skein
// doctor: port as machine.toml names it, and what the Engine under state,
// where one answers, said it answers at.
func Words(state string, port int, engine Engine) string {
	served, err := answered(state, engine)
	switch {
	case err != nil && port == 0:
		return "off for new sessions: " + err.Error()
	case err != nil:
		return fmt.Sprintf("set to port %d, and new sessions ask by the hook program: %v", port, err)
	case port == 0 && served == 0:
		return "off (the default); engine.http_hook in machine.toml names a port"
	case port == 0:
		return fmt.Sprintf("off for new sessions; the Engine answers at 127.0.0.1:%d until it starts again", served)
	case served != port:
		return fmt.Sprintf("set to port %d, where the Engine does not answer yet: it reads engine.http_hook as it starts, and sessions ask by the hook program until then", port)
	}
	return fmt.Sprintf("on, at 127.0.0.1:%d (engine.http_hook in machine.toml); a session asks there from its next start", port)
}
