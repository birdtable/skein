package superset

// Superset's own mark on an agent's tab (working, needs you, done), and no
// second copy of the agent. Superset draws the mark from what its hook tells
// it, and brings an agent back only where the hook told it the session too.
// The hook's line in Claude's settings finds the hook by SUPERSET_HOME_DIR, so
// a start gives the agent a folder of its own there, whose hook passes on what
// the agent does and leaves out which session it is.
//
// What goes round that folder says nothing at all: the names Superset's hook
// finds its terminal by are out of the agent's environment. Read in Superset
// 2.0.21's source, December 2026.

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/birdtable/go-files/write"
	"github.com/birdtable/go-shell/shell"
)

// scriptName is the script a start runs an agent through.
const scriptName = "agent.sh"

// folderSuffix ends the name of the folder an agent starts through.
const folderSuffix = ".terminal"

// agentText runs a program in a Superset terminal. The rest of Superset's
// folder is linked, for what else reads it there: Superset 2.0.21 writes its
// login, and the lock beside it, where the link leads. A file that is no link
// was written here, and is never written over. Where Superset has no hook the
// program runs all the same.
const agentText = `#!/bin/sh
# Written by skein: it starts an agent whose hook tells Superset what the agent
# does, and never which session it is.
here=$(cd "$(dirname "$0")" && pwd)
home=${SUPERSET_HOME_DIR:-$PARADEV_HOME_DIR}
term=${SUPERSET_TERMINAL_ID:-$PARADEV_TERMINAL_ID}
unset HOOKNAMES
login=$here/home/config.json
if [ -e "$login" ] && [ ! -L "$login" ]; then
  # this Superset puts a new file where a link stood: a login written here would
  # never reach the person's, so the agent has Superset's own folder and no mark
  home=
fi
if [ -n "$here" ] && [ -n "$term" ] && [ -n "$home" ] && [ "$home" != "$here/home" ] && [ -x "$home/hooks/notify.sh" ]; then
  for e in "$home"/* "$home"/.[!.]* "$home"/hooks/*; do
    name=${e#"$home"/}
    at=$here/home/$name
    case $name in hooks | hooks/notify.sh) continue ;; esac
    [ -e "$e" ] || continue
    if [ -e "$at" ] && [ ! -L "$at" ]; then continue; fi
    ln -sfn "$e" "$at" 2>/dev/null
  done
  SKEIN_SUPERSET_HOME=$home
  SKEIN_SUPERSET_TERMINAL=$term
  SUPERSET_HOME_DIR=$here/home
  PATH=$here/bin:$PATH
  export SKEIN_SUPERSET_HOME SKEIN_SUPERSET_TERMINAL SUPERSET_HOME_DIR PATH
fi
exec "$@"
`

// hookText is what stands where Superset's hook does. It passes on the fields
// it names and no other, so a new one that names the session stays here too.
const hookText = `#!/bin/sh
# Written by skein: Superset's own hook, told what the agent does and never
# which session it is.
real=$SKEIN_SUPERSET_HOME/hooks/notify.sh
[ -n "$SKEIN_SUPERSET_TERMINAL" ] && [ -x "$real" ] || exit 0
if [ -n "$1" ]; then in=$1; else in=$(cat); fi
# a tool's own input can name an agent too, and comes after Claude's fields
fields=${in%%'"tool_input"'*}
word() {
  printf '%s' "$fields" | grep -oE "\"$1\"[[:space:]]*:[[:space:]]*\"[^\"]*\"" | head -n 1 | sed 's/^[^:]*:[[:space:]]*//'
}
text() {
  printf '%s' "$fields" | grep -oE "\"$1\"[[:space:]]*:[[:space:]]*\"(\\\\.|[^\"\\\\])*\"" | head -n 1 | sed 's/^[^:]*:[[:space:]]*//'
}
event=$(word hook_event_name)
[ -n "$event" ] || exit 0
out="{\"hook_event_name\":$event"
for key in agent_id agent_type; do
  value=$(word "$key")
  [ -z "$value" ] || out="$out,\"$key\":$value"
done
for key in last_assistant_message message error_details error_message; do
  value=$(text "$key")
  [ -z "$value" ] || out="$out,\"$key\":$value"
done
SUPERSET_HOME_DIR=$SKEIN_SUPERSET_HOME
SUPERSET_TERMINAL_ID=$SKEIN_SUPERSET_TERMINAL
export SUPERSET_HOME_DIR SUPERSET_TERMINAL_ID
printf '%s' "$out}" | "$real"
`

// callText is superset, and paradev, on the agent's PATH: the program itself,
// with Superset's real folder, which holds its login. superset is the program
// the start found, by its full path; where that is gone, or for paradev, it is
// the one on PATH, then the one in Superset's own folder.
const callText = `#!/bin/sh
# Written by skein: the program of this name, with Superset's own folder.
here=$(cd "$(dirname "$0")" && pwd)
rest=
set -f
IFS=:
for d in $PATH; do
  [ "$d" = "$here" ] || rest=$rest${rest:+:}$d
done
unset IFS
set +f
PATH=$rest
SUPERSET_HOME_DIR=$SKEIN_SUPERSET_HOME
export PATH SUPERSET_HOME_DIR
name=${0##*/}
program=
[ "$name" != superset ] || program=FOUND
[ -x "$program" ] || program=$(command -v "$name")
[ -x "$program" ] || program=$SKEIN_SUPERSET_HOME/bin/$name
if [ ! -x "$program" ]; then
  echo "$name is not installed, or not on PATH" >&2
  exit 127
fi
exec "$program" "$@"
`

// agentScript writes the folder agent starts through, and is its script.
// program is the superset the start found, "" for none.
func (s *Launcher) agentScript(project, agent, program string) (string, error) {
	dir, err := s.agentFolder(project, agent)
	if err != nil {
		return "", err
	}
	found, err := shell.Quote(shell.POSIX, []string{filepath.ToSlash(program)})
	if err != nil {
		return "", err
	}
	call := strings.Replace(callText, "FOUND", found, 1)
	script := filepath.Join(dir, scriptName)
	for p, text := range map[string]string{
		script: strings.Replace(agentText, "HOOKNAMES", strings.Join(hookNames(), " "), 1),
		filepath.Join(dir, "home", "hooks", "notify.sh"): hookText,
		filepath.Join(dir, "bin", supersetProgram):       call,
		filepath.Join(dir, "bin", "paradev"):             call,
	} {
		if err := writeScript(p, text); err != nil {
			return "", err
		}
	}
	return script, nil
}

// agentFolder is where agentScript writes, beside the agent's record.
func (s *Launcher) agentFolder(project, agent string) (string, error) {
	p, err := s.recordPath(project, agent)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(p, ".json") + folderSuffix, nil
}

func writeScript(p, text string) error {
	if b, err := os.ReadFile(p); err == nil && string(b) == text { //nolint:gosec // the launcher's own file
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return write.File(p, []byte(text), write.Mode(0o700))
}
