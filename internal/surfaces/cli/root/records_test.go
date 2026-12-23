package root

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// A handException is one flag the word list matches that hands no records
// to whoever types it: the command's path, the flag, and why it passes.
type handException struct{ path, flag, why string }

// handExceptions are the guard's named exceptions, each one flag of one
// command. Each must still match a flag the guard would refuse, or the test
// fails, so none outlives its flag.
var handExceptions = []handException{ //nolint:gochecknoglobals // a fixed list, read only
	{"skein job", "--shell", "runs a job's argv through the caller's shell; reads no records"},
	{"skein data restore", "--machine-db", "a yes or no that picks the machine's backup, not the fleet's; takes no query and prints no records"},
}

// handQueries lists every place in the tree under c, hidden commands too, that
// offers to query the records by hand.
func handQueries(c *cobra.Command) []string {
	found, _ := handQueriesExcept(c, handExceptions)
	return found
}

// handQueriesExcept is handQueries, passing the flags except names, and
// which of except passed one.
func handQueriesExcept(c *cobra.Command, except []handException) (found []string, used map[handException]bool) {
	// The words a command, an alias, an argument or a flag takes when it
	// hands the records to whoever types it.
	byHand := []string{"database", "db", "duckdb", "query", "repl", "select", "shell", "sql", "sqlite", "where"}
	used = map[handException]bool{}
	matches := func(text string) bool {
		words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) })
		return slices.ContainsFunc(words, func(w string) bool { return slices.Contains(byHand, w) })
	}
	check := func(what, text string) {
		if matches(text) {
			found = append(found, c.CommandPath()+": "+what+" "+text)
		}
	}
	check("usage", c.Use)
	for _, a := range c.Aliases {
		check("alias", a)
	}
	flag := func(f *pflag.Flag) {
		name := "--" + f.Name
		if i := slices.IndexFunc(except, func(e handException) bool { return e.path == c.CommandPath() && e.flag == name }); i >= 0 && matches(name) {
			used[except[i]] = true
			return
		}
		check("flag", name)
	}
	c.Flags().VisitAll(flag)
	c.PersistentFlags().VisitAll(flag)
	for _, k := range c.Commands() {
		more, u := handQueriesExcept(k, except)
		found = append(found, more...)
		for e := range u {
			used[e] = true
		}
	}
	return found, used
}

// staleExceptions are the exceptions of except that passed no flag of the
// tree under c: a flag renamed or gone, or one the word list no longer
// matches.
func staleExceptions(c *cobra.Command, except []handException) []string {
	_, used := handQueriesExcept(c, except)
	var stale []string
	for _, e := range except {
		if !used[e] {
			stale = append(stale, fmt.Sprintf("%s %s is an exception to the hand-query guard (%s) that passes no flag the guard refuses: delete it", e.path, e.flag, e.why))
		}
	}
	return stale
}

// The records are read through the commands and the view, each asking its own
// question: no command takes one from a person.
func TestNoCommandQueriesTheRecordsByHand(t *testing.T) { //nolint:paralleltest // builds the command tree, which sets the package's rerun
	for _, f := range handQueries(newRoot("", "")) {
		t.Error(f)
	}
	for _, f := range staleExceptions(newRoot("", ""), handExceptions) {
		t.Error(f)
	}
}

// An exception that passes no flag fails, naming itself, and one passes only
// its own command's flag: the same flag name on another command is still
// refused.
//
// What it costs when this fails: an exception outlives the flag it was
// written for and passes whatever takes the name next, on any command.
func TestAHandQueryExceptionPassesOnlyItsFlagAndNeverGoesStale(t *testing.T) { //nolint:paralleltest // builds the command tree, which sets the package's rerun
	gone := handException{"skein job", "--sql", "a flag no command has"}
	if stale := staleExceptions(newRoot("", ""), append(slices.Clone(handExceptions), gone)); len(stale) != 1 || !strings.Contains(stale[0], "skein job --sql") {
		t.Errorf("a stale exception: %q", stale)
	}
	tree := newRoot("", "")
	other := &cobra.Command{Use: "records"}
	other.Flags().Bool("shell", false, "")
	tree.AddCommand(other)
	if found, _ := handQueriesExcept(tree, handExceptions); !slices.Contains(found, "skein records: flag --shell") {
		t.Errorf("--shell on another command passed: %q", found)
	}
}

func TestTheHandQueryGuardFindsAPlantedCommand(t *testing.T) { //nolint:paralleltest // builds the command tree, which sets the package's rerun
	for name, planted := range map[string]*cobra.Command{
		"a command":        {Use: "query"},
		"a hidden command": {Use: "sql <statement>", Hidden: true},
		"an alias":         {Use: "records", Aliases: []string{"db"}},
		"an argument":      {Use: "records <sql>"},
	} {
		tree := newRoot("", "")
		tree.AddCommand(planted)
		if len(handQueries(tree)) == 0 {
			t.Errorf("%s passed", name)
		}
	}
	tree := newRoot("", "")
	under := &cobra.Command{Use: "records"}
	under.Flags().String("where", "", "")
	tree.Commands()[0].AddCommand(under)
	if len(handQueries(tree)) == 0 {
		t.Error("a flag on a command under another passed")
	}
}
