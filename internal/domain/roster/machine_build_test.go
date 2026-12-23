package roster

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// FuzzMachine: whatever machine.toml holds, it is a config or an error,
// never a panic.
func FuzzMachine(f *testing.F) {
	f.Add([]byte("[launcher]\nkind = \"ssh\"\nhost = \"box\"\n"))
	f.Add([]byte("cap = 4\n[profiles.mini]\nram = \"64G\"\n[accounts]\nhomes = [{ label = \"w\", dir = \"/x\" }]\n"))
	f.Add([]byte("[guards]\naccount = 1\n"))
	f.Add([]byte("cap = 1e999\n[[accounts.homes]]\n"))
	f.Add([]byte("[floor]\nwrite = true\n"))
	f.Add([]byte("[disk]\nwatch = [\"/acme/cache\", \"\", 3]\n"))
	f.Add([]byte("[jobs.t]\nslots = 1\nexamples = [\"make race\", \"\"]\n"))
	f.Add([]byte("[push]\ngate = \"light\"\nhosted = [\"new-tests\", \"\"]\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		c, err := parseMachine("machine.toml", b)
		if err != nil {
			return
		}
		for _, h := range c.Accounts.Homes {
			if h.Label == "" || h.Dir == "" {
				t.Fatalf("an empty home was read: %+v", h)
			}
		}
	})
}

// A key of the worker process a fleet no longer has is read past, each with
// one warning at its line, and the file it is in stays in force: the guards,
// the accounts and the Engine's own keys beside it.
//
// What it costs when this fails: an update leaves a machine with no account
// guard, no job slots and no launcher over a tuning key that does nothing.
func TestAWorkersKeyIsReadPastAndTheRestStands(t *testing.T) {
	t.Parallel()
	body := "[guards]\naccount_reserve = 80\n\n[engine]\nworker_memory = \"1G\"\nrest_after = \"2h\"\nworker_gc = 50\nworker_profile = \"/acme/p\"\n\n" +
		"[[accounts.homes]]\nlabel = \"work\"\ndir = \"~/.claude-work\"\n"
	c, err := parseMachine("machine.toml", []byte(body))
	if err != nil {
		t.Fatalf("the file is refused whole: %v", err)
	}
	if r := c.Guards.AccountReserve; r == nil || *r != 80 || len(c.Accounts.Homes) != 1 || c.Accounts.Homes[0].Label != "work" || c.Engine.RestAfter != "2h" {
		t.Errorf("what stands beside the keys is not in force: %+v %+v %+v", c.Guards, c.Accounts, c.Engine)
	}
	var got []string
	for _, u := range c.Unknown {
		got = append(got, fmt.Sprintf("%d: %s", u.Line, u.Msg))
	}
	const why = " does nothing any more: a fleet's rounds run inside the Engine. Delete the line."
	if want := []string{"5: engine.worker_memory" + why, "7: engine.worker_gc" + why, "8: engine.worker_profile" + why}; !slices.Equal(got, want) {
		t.Errorf("the warnings are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A table this build does not read, such as one a launcher an earlier
// build had kept here, is one warning at its line and read past:
// it blocks no start, and nothing in it turns anything on.
//
// What it costs when this fails: a machine.toml written for an earlier
// build stops every project on the machine, or an old allow_host switches
// on something its owner no longer has.
func TestATableThisBuildDoesNotReadIsWarnedAndOpensNothing(t *testing.T) {
	t.Parallel()
	c, err := parseMachine("machine.toml", []byte("cap = 4\n[runner]\nurl = \"https://box.example.com\"\nallow_host = true\n"))
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	var said []string
	for _, u := range c.Unknown {
		said = append(said, fmt.Sprintf("%d: %s", u.Line, u.Msg))
	}
	if want := []string{"2: runner is not a key skein knows (expected a top-level key)"}; !slices.Equal(said, want) {
		t.Errorf("warnings: %q, want %q", said, want)
	}
	plain, err := parseMachine("machine.toml", []byte("cap = 4\n"))
	if err != nil {
		t.Fatal(err)
	}
	c.Unknown = nil
	if !reflect.DeepEqual(c, plain) {
		t.Errorf("the old table changed what was read:\n%+v\nwant\n%+v", c, plain)
	}
}

// An unknown key in machine.toml is refused in the security class (locked,
// [guards], [accounts]), where a typo read as the default leaves a limit
// off, and anywhere else is a warning with its line and the key it likely
// meant, the file read past it, so one machine.toml written for a newer
// skein does not stop every project on the machine.
func TestAnUnknownMachineKeyIsRefusedOnlyInTheSecurityClass(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]string{
		"capp = 2\n":                    "1: capp is not a key skein knows (expected a top-level key). Did you mean cap?",
		"[memory]\nswap_usd = \"4G\"\n": "2: memory.swap_usd is not a key skein knows (expected a key of [memory]). Did you mean swap_used?",
		"[jobs.t]\nslots = 1\nslot = 1\ncommands = [\"Bash(x)\"]\n":                 "3: jobs.t.slot is not a key skein knows (expected a key of [jobs.t]). Did you mean slots?",
		"[jobs.t]\nslots = 1\ncommands = [\"Bash(x*)\"]\nexcepts = [\"Bash(x)\"]\n": "4: jobs.t.excepts is not a key skein knows (expected a key of [jobs.t]). Did you mean except?",
		// go-toml leaves an inline table's key out of the path it names:
		// the whole path, and its nearest.
		"[jobs]\nheavy = { slots = 1, commands = [\"Bash(x)\"], slotz = 1 }\n": "2: jobs.heavy.slotz is not a key skein knows (expected a key of [jobs.heavy]). Did you mean slots?",
		"[disk]\nfree = \"9G\"\n":         "2: disk.free is not a key skein knows (expected a key of [disk])",
		"[notify]\nstal_after = \"1m\"\n": "2: notify.stal_after is not a key skein knows (expected a key of [notify]). Did you mean stall_after?",
		// a misspelt table: the nearest is for the table, not the key under it
		"[jbos.t]\nslots = 1\n": "1: jbos.t is not a key skein knows (expected a top-level key). Did you mean jobs?",
		// a dotted key is told whole, and its class read from its last part:
		// store alone is a letter from scope, which is refused
		"[engine]\nstore.keep_days = 3\n": "2: engine.store.keep_days is not a key skein knows (expected a key of [engine])",
		"[engine]\nnewer = { a = 1 }\n":   "2: engine.newer is not a key skein knows (expected a key of [engine])",
		// a whole table of a newer skein's, near nothing this one knows
		"cap = 3\n[future]\nx = 1\n": "2: future is not a key skein knows (expected a top-level key)",
		// a runtime's name is no misspelt claude_ai_skills
		"[runtimes.claude]\nversion = \"2.1\"\n": "1: runtimes.claude is not a key skein knows (expected a top-level key)",
		"runtimes.claude = \"2.1\"\n":            "1: runtimes.claude is not a key skein knows (expected a top-level key)",
	} {
		c, err := parseMachine("machine.toml", []byte(body))
		if err != nil {
			t.Errorf("%q: refused: %v", body, err)
			continue
		}
		if len(c.Unknown) != 1 || fmt.Sprintf("%d: %s", c.Unknown[0].Line, c.Unknown[0].Msg) != want {
			t.Errorf("%q: warned %+v, want %q", body, c.Unknown, want)
		}
	}
	for body, want := range map[string]string{
		"lockd = [\"cap\"]\n":                     "machine.toml:1: lockd is not a key skein knows (expected a top-level key)",
		"[guards]\naccount_reserv = 90\n":         "machine.toml:2: guards.account_reserv is not a key skein knows (expected a key of [guards]). Did you mean account_reserve?",
		"[accounts]\nhomes = []\nthreshold = 9\n": "machine.toml:3: accounts.threshold is not a key skein knows (expected a key of [accounts])",
		// A warned key beside a refused one: the refusal names only its own.
		"capp = 2\nlockd = [\"cap\"]\n": "machine.toml:2: lockd is not a key skein knows (expected a top-level key)",
		// a number skein can't hold, under a key it does not know: refused, not warned of
		"[future]\nx = 1e999\n": "machine.toml:2: unable to parse float: strconv.ParseFloat: parsing \"1e999\": value out of range",
		// under [runtimes] too, a guard's name is not read past
		"runtimes.deny = [\"x\"]\n":  "machine.toml:1: runtimes.deny is not a key skein knows (expected a top-level key)",
		"runtimes.claud = \"2.1\"\n": "machine.toml:1: runtimes.claud is not a key skein knows (expected a top-level key)",
	} {
		if _, err := parseMachine("machine.toml", []byte(body)); err == nil || err.Error() != want {
			t.Errorf("%q: got %v, want %q", body, err, want)
		}
	}
}

// A machine.toml in the shape a later skein reads (its machine's region and
// tenant, a version for each runtime) loads in this one: the keys nothing here
// acts on are each named, and the rest is in force.
//
// What it costs when this fails: one machine.toml shared with a newer skein
// stops every fleet on the machine.
func TestAMachineFileOfALaterShapeLoads(t *testing.T) {
	t.Parallel()
	c, err := parseMachine("machine.toml", []byte("cap = 4\nregion = \"eu\"\ntenant = \"acme\"\n[runtimes.claude]\nversion = \"2.1\"\n[store]\nkeep_days = 9\n"))
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	var said []string
	for _, u := range c.Unknown {
		said = append(said, fmt.Sprintf("%d: %s", u.Line, u.Msg))
	}
	if want := []string{"2: region is not a key skein knows (expected a top-level key)", "3: tenant is not a key skein knows (expected a top-level key)", "4: runtimes.claude is not a key skein knows (expected a top-level key)"}; !slices.Equal(said, want) {
		t.Errorf("warned %q, want %q", said, want)
	}
	if c.Cap == nil || *c.Cap != 4 || c.Store.KeepDays == nil || *c.Store.KeepDays != 9 {
		t.Errorf("the keys this skein acts on were not read: cap %v, keep_days %v", c.Cap, c.Store.KeepDays)
	}
}

// A value of the wrong kind is refused at its line, its key named whole, and
// every one the file holds is told at once.
func TestAMachineValueOfTheWrongKindIsRefusedByItsKey(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]string{
		"cap = \"two\"\n":                      "machine.toml:1: cap is a string here, an integer was expected",
		"[guards]\naccount = 1\n":              "machine.toml:2: guards.account is an integer here, a boolean was expected (true or false)",
		"launcher = \"ssh\"\n":                 "machine.toml:1: launcher is a string here, a table was expected",
		"cap = \"two\"\n[disk]\nwatch = [3]\n": "machine.toml:1: cap is a string here, an integer was expected\nmachine.toml:3: disk.watch is an integer here, a string was expected",
	} {
		if _, err := parseMachine("machine.toml", []byte(body)); err == nil || err.Error() != want {
			t.Errorf("%q: got %v, want %q", body, err, want)
		}
	}
}

// A threshold that is no size, and a Claude home with no label or no dir, is
// refused by its key: a guard or an account read as unset is off in silence.
func TestAMachineThresholdOrHomeThatIsNoneIsRefused(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]string{
		"[memory]\nswap_used = \"lots\"\n":                                                         "machine.toml:2: memory.swap_used: ",
		"[memory]\navailable = \"lots\"\n":                                                         "machine.toml:2: memory.available: ",
		"[accounts]\nhomes = [{ dir = \"/x\" }]\n":                                                 "machine.toml:2: accounts.homes[0] needs a label and a dir",
		"[accounts]\nhomes = [{ label = \"w\" }]\n":                                                "machine.toml:2: accounts.homes[0] needs a label and a dir",
		"[accounts]\nhomes = [{ label = \"w\", dir = \"/x\" }, { label = \"w\", dir = \"/y\" }]\n": "machine.toml:2: accounts.homes label \"w\" is there twice",
	} {
		if _, err := parseMachine("machine.toml", []byte(body)); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", body, err, want)
		}
	}
}
