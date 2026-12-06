package dirs

import (
	"testing"

	"github.com/birdtable/go-files/appdirs"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// folderCase is one environment and the folders skein uses under it, as
// skein found them before Dirs (#3455): written from the code of
// ede02839, so a change that moves a folder on Linux or macOS fails here.
type folderCase struct {
	name string
	env  map[string]string // HOME and the XDG variables; a missing one is unset
	// want, by folder: state, data (a project's home is <data>/<project>),
	// config (machine.toml's folder), and the agent's own files.
	state, data, config, binding, scratch, tmp, project string
}

// folderCases is the environments the folder tests read, made new for each,
// so no test can change another's.
func folderCases() []folderCase {
	return []folderCase{
		{
			name:  "no XDG variable",
			env:   map[string]string{"HOME": "/home/you"},
			state: "/home/you/.local/state/skein", data: "/home/you/.local/share/skein", config: "/home/you/.config/skein",
			binding: "/home/you/.local/state/skein/acme/agents/hub/session.json",
			scratch: "/home/you/.local/state/skein/acme/agents/hub/scratch",
			tmp:     "/home/you/.local/state/skein/acme/agents/hub/tmp",
			project: "/home/you/.local/share/skein/acme",
		},
		{
			name:  "every XDG variable",
			env:   map[string]string{"HOME": "/home/you", "XDG_STATE_HOME": "/x/state", "XDG_DATA_HOME": "/x/data", "XDG_CONFIG_HOME": "/x/config"},
			state: "/x/state/skein", data: "/x/data/skein", config: "/x/config/skein",
			binding: "/x/state/skein/acme/agents/hub/session.json",
			scratch: "/x/state/skein/acme/agents/hub/scratch",
			tmp:     "/x/state/skein/acme/agents/hub/tmp",
			project: "/x/data/skein/acme",
		},
		{
			name:  "XDG_STATE_HOME alone",
			env:   map[string]string{"HOME": "/home/you", "XDG_STATE_HOME": "/x/state"},
			state: "/x/state/skein", data: "/home/you/.local/share/skein", config: "/home/you/.config/skein",
			binding: "/x/state/skein/acme/agents/hub/session.json",
			scratch: "/x/state/skein/acme/agents/hub/scratch",
			tmp:     "/x/state/skein/acme/agents/hub/tmp",
			project: "/home/you/.local/share/skein/acme",
		},
		{
			name:  "XDG_DATA_HOME alone",
			env:   map[string]string{"HOME": "/home/you", "XDG_DATA_HOME": "/x/data"},
			state: "/home/you/.local/state/skein", data: "/x/data/skein", config: "/home/you/.config/skein",
			binding: "/home/you/.local/state/skein/acme/agents/hub/session.json",
			scratch: "/home/you/.local/state/skein/acme/agents/hub/scratch",
			tmp:     "/home/you/.local/state/skein/acme/agents/hub/tmp",
			project: "/x/data/skein/acme",
		},
		{
			name:  "XDG_CONFIG_HOME alone",
			env:   map[string]string{"HOME": "/home/you", "XDG_CONFIG_HOME": "/x/config"},
			state: "/home/you/.local/state/skein", data: "/home/you/.local/share/skein", config: "/x/config/skein",
			binding: "/home/you/.local/state/skein/acme/agents/hub/session.json",
			scratch: "/home/you/.local/state/skein/acme/agents/hub/scratch",
			tmp:     "/home/you/.local/state/skein/acme/agents/hub/tmp",
			project: "/home/you/.local/share/skein/acme",
		},
		{
			name:  "XDG variables set empty",
			env:   map[string]string{"HOME": "/home/you", "XDG_STATE_HOME": "", "XDG_DATA_HOME": "", "XDG_CONFIG_HOME": ""},
			state: "/home/you/.local/state/skein", data: "/home/you/.local/share/skein", config: "/home/you/.config/skein",
			binding: "/home/you/.local/state/skein/acme/agents/hub/session.json",
			scratch: "/home/you/.local/state/skein/acme/agents/hub/scratch",
			tmp:     "/home/you/.local/state/skein/acme/agents/hub/tmp",
			project: "/home/you/.local/share/skein/acme",
		},
	}
}

// Read gives every folder of folderCases where skein had it, on Linux and on
// macOS, byte for byte: the move onto go-files appdirs moves nothing (#3455).
//
// What it costs when this fails: a user's state, roster homes or
// machine.toml are looked for in a new place once the callers take Dirs.
func TestReadPutsTheFoldersWhereTheyWere(t *testing.T) {
	t.Parallel()
	for _, goos := range []string{"linux", "darwin"} {
		for _, c := range folderCases() {
			d, err := Read(goos, c.env["HOME"], func(k string) string { return c.env[k] })
			if err != nil {
				t.Fatalf("%s, %s: %v", goos, c.name, err)
			}
			got := map[string]string{"state": d.State, "data": d.Data, "config": d.Config}
			if got["binding"], err = d.Binding("acme", "hub"); err != nil {
				t.Fatal(err)
			}
			if got["scratch"], err = d.Scratch("acme", "hub"); err != nil {
				t.Fatal(err)
			}
			if got["tmp"], err = d.Tmp("acme", "hub"); err != nil {
				t.Fatal(err)
			}
			if got["project"], err = d.ProjectHome("acme", ""); err != nil {
				t.Fatal(err)
			}
			want := map[string]string{"state": c.state, "data": c.data, "config": c.config, "binding": c.binding, "scratch": c.scratch, "tmp": c.tmp, "project": c.project}
			for k, w := range want {
				if got[k] != w {
					t.Errorf("%s, %s: %s %s, want %s", goos, c.name, k, got[k], w)
				}
			}
		}
	}
}

// The two places Read differs from the code before it, each by the XDG spec
// and agreed on #3455: a relative XDG variable reads as unset, where it was
// used as given, and a home that is not an absolute path is refused, where
// a set XDG_STATE_HOME went on without one.
func TestReadTakesNoRelativeFolder(t *testing.T) {
	t.Parallel()
	env := map[string]string{"XDG_STATE_HOME": "rel/state"}
	d, err := Read("linux", "/home/you", func(k string) string { return env[k] })
	if err != nil || d.State != "/home/you/.local/state/skein" {
		t.Errorf("a relative XDG_STATE_HOME: %s %v, want the home's", d.State, err)
	}
	if _, err := Read("linux", "", func(string) string { return "/x" }); err == nil {
		t.Error("no home folder was taken")
	}
}

// Read builds Dirs from the environment it is handed and reads nothing of
// the process: the process names one state folder, the value another, and
// the value's is the one (#3455).
//
// What it costs when this fails: a test that hands skein its folders writes
// in the person's real state, and two tests side by side share one.
func TestTheFoldersComeFromTheValueNotTheProcess(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/process/state")
	t.Setenv("XDG_CONFIG_HOME", "/process/config")
	t.Setenv("HOME", "/process/home")
	env := map[string]string{"XDG_STATE_HOME": "/given/state"}
	d, err := Read("linux", "/given/home", func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if d.State != "/given/state/skein" || d.Config != "/given/home/.config/skein" || d.Home != "/given/home" {
		t.Errorf("the folders were read from the process: %+v", d)
	}
}

// On Linux, macOS and Windows the five base folders are the ones go-files
// appdirs gives in the XDG layout, Windows' under LOCALAPPDATA, and the home
// is the one handed in.
func TestTheBaseFoldersAreAppdirs(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ goos, home string }{{"linux", "/home/you"}, {"darwin", "/Users/you"}, {"windows", `C:\Users\you`}} {
		env := map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000", "LOCALAPPDATA": `C:\Users\you\AppData\Local`}
		getenv := func(k string) string { return env[k] }
		d, err := Read(c.goos, c.home, getenv)
		if err != nil {
			t.Fatalf("%s: %v", c.goos, err)
		}
		f, _ := appdirs.For(c.goos, "skein", c.home, getenv, appdirs.XDG)
		if want := (paths.Dirs{Home: c.home, Config: f.Config, State: f.State, Cache: f.Cache, Run: f.Run, Data: f.Data}); d != want {
			t.Errorf("%s: %+v, want %+v", c.goos, d, want)
		}
		if c.goos == "windows" && d.State != `C:\Users\you\AppData\Local\skein\State` {
			t.Errorf("windows: the state folder is %s, not under LOCALAPPDATA", d.State)
		}
	}
}

// ReadHere is Read on the system it is built for, with the home read from the
// environment it is handed by appdirs.HomeVar, as os.UserHomeDir reads it
// there; a nil environment gives no home, which it refuses, and never reads
// the process's own.
//
// What it costs when this fails: the entry's folders are not the ones it was
// run with, or a test handed no environment writes in the person's home.
func TestReadHereReadsTheHomeFromTheEnvironmentItIsHanded(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	env := map[string]string{appdirs.HomeVar: home}
	getenv := func(k string) string { return env[k] }
	d, err := ReadHere(getenv)
	if err != nil {
		t.Fatal(err)
	}
	f, _ := appdirs.HereWith("skein", appdirs.XDG, getenv)
	if want := (paths.Dirs{Home: home, RealHome: d.RealHome, Config: f.Config, State: f.State, Cache: f.Cache, Run: f.Run, Data: f.Data}); d != want || d.Home == "" {
		t.Errorf("%+v, want %+v", d, want)
	}
	if _, err := ReadHere(nil); err == nil {
		t.Error("no environment, so no home, and ReadHere gave folders")
	}
}
