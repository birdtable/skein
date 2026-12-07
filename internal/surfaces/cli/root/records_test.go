package root

import (
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// handQueries lists every place in the tree under c, hidden commands too, that
// offers to query the records by hand.
func handQueries(c *cobra.Command) []string {
	// The words a command, an alias, an argument or a flag takes when it
	// hands the records to whoever types it.
	byHand := []string{"database", "db", "duckdb", "query", "repl", "select", "shell", "sql", "sqlite", "where"}
	var found []string
	check := func(what, text string) {
		words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) })
		if slices.ContainsFunc(words, func(w string) bool { return slices.Contains(byHand, w) }) {
			found = append(found, c.CommandPath()+": "+what+" "+text)
		}
	}
	check("usage", c.Use)
	for _, a := range c.Aliases {
		check("alias", a)
	}
	flag := func(f *pflag.Flag) { check("flag", "--"+f.Name) }
	c.Flags().VisitAll(flag)
	c.PersistentFlags().VisitAll(flag)
	for _, k := range c.Commands() {
		found = append(found, handQueries(k)...)
	}
	return found
}

// The records are read through the commands and the view, each asking its own
// question: no command takes one from a person.
func TestNoCommandQueriesTheRecordsByHand(t *testing.T) { //nolint:paralleltest // builds the command tree, which sets the package's rerun
	for _, f := range handQueries(newRoot("", "")) {
		t.Error(f)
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
