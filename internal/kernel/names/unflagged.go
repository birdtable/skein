package names

import (
	"slices"
	"strings"
)

// switches and valued are the flags every command takes, without a value and
// with one. surfaces/cli/root declares them, and a test there holds the two
// together.
func switches() []string {
	return []string{"--dry-run", "--quiet", "--json", "--plain", "--no-color", "--no-input", "--yes", "--debug", "--version", "--help"}
}

func valued() []string { return []string{"--file", "--fleet", "--project"} }

// shortSwitches are the letters of the switches, which one word may bunch.
const shortSwitches = "nqyh"

// Unflagged is args, the words of a skein line after the program, without the
// flags every command takes, so that a guard finds the noun and the verb
// where the command tree does. Before the noun another flag goes too, with
// the word after it where it names no value of its own, as the tree takes it;
// between the noun and the verb one that names its value goes. What follows a
// -- is another program's, and stays.
func Unflagged(args []string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return append(out, args[i:]...)
		}
		name, _, given := strings.Cut(a, "=")
		long := strings.HasPrefix(a, "--")
		switch {
		case !strings.HasPrefix(a, "-") || a == "-":
			out = append(out, a)
		case slices.Contains(switches(), name), !long && len(name) > 1 && strings.Trim(name[1:], shortSwitches) == "":
		case slices.Contains(valued(), name):
			if !given {
				i++
			}
		case len(out) == 0:
			if !given && (long || len(a) == 2) {
				i++
			}
		case len(out) == 1 && given:
		default:
			out = append(out, a)
		}
	}
	return out
}
