package repo

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The markers .golangci.yml's rendered blocks sit between: the forbidigo rows in the preset's
// shared-calls slot, and their exclusions at the head of skein's overrides.
const (
	callsBegin  = "        # slot shared-calls begin\n"
	callsEnd    = "        # slot shared-calls end\n"
	sparedBegin = "      # shared-calls spared begin: rendered from .gragas/uses.yaml's calls (#3861), never written here\n"
	sparedEnd   = "      # shared-calls spared end\n"
)

// callsPrefix is the start of a rendered row's message, which its exclusions match.
func callsPrefix(pick string) string { return "arch.shared.8: register row " + pick + ":" }

// yamlRegex is a regular expression as .golangci.yml writes it in a double-quoted text.
func yamlRegex(s string) string { return strings.ReplaceAll(regexp.QuoteMeta(s), `\`, `\\`) }

// renderCalls is the forbidigo rows and the exclusions uses.yaml's calls make: one row a pick,
// its owner spared by path, and the files still on the call spared by name until their ticket.
func renderCalls(rows []usesRow) (forbid, spared string, faults []string) {
	var f, s strings.Builder
	f.WriteString("        # rendered from .gragas/uses.yaml's calls (#3861), never written here:\n")
	f.WriteString("        # TestTheSharedCallsAreRenderedFromTheRegister holds the two equal.\n")
	for _, r := range rows {
		if r.section != "calls" {
			continue
		}
		c := r.field
		if c["pick"] == "" || c["forbid"] == "" || c["why"] == "" || c["instead"] == "" || c["owner"] == "" || c["owner_why"] == "" || !regexp.MustCompile(`^#\d+$`).MatchString(c["ticket"]) {
			faults = append(faults, fmt.Sprintf("calls row %q is not whole: pick, forbid, why, instead, owner, owner_why and a ticket #N", c["pick"]))
			continue
		}
		for _, re := range []string{c["forbid"], c["owner"]} {
			if _, err := regexp.Compile(re); err != nil {
				faults = append(faults, fmt.Sprintf("calls row %s: %v", c["pick"], err))
			}
		}
		fmt.Fprintf(&f, "        - pattern: %s\n          msg: %q\n", c["forbid"], callsPrefix(c["pick"])+" "+c["why"]+"; instead: "+c["instead"])
		text := yamlRegex(callsPrefix(c["pick"]))
		fmt.Fprintf(&s, "      # %s: %s.\n      - path: %s\n        linters: [forbidigo]\n        text: \"%s\"\n", c["pick"], c["owner_why"], c["owner"], text)
		byTicket, tickets := map[string][]string{}, []string{}
		for e := range strings.FieldsSeq(c["spared"]) {
			p, tk := sparedEntry(e, c["ticket"])
			if !regexp.MustCompile(`^#\d+$`).MatchString(tk) {
				faults = append(faults, fmt.Sprintf("calls row %s: spared %s names no ticket #N", c["pick"], e))
				continue
			}
			if byTicket[tk] == nil {
				tickets = append(tickets, tk)
			}
			byTicket[tk] = append(byTicket[tk], regexp.QuoteMeta(p))
		}
		for _, tk := range tickets {
			fmt.Fprintf(&s, "      # %s: the files still on the call, until %s moves them; the list only falls.\n      - path: ^(%s)$\n        linters: [forbidigo]\n        text: \"%s\"\n", c["pick"], tk, strings.Join(byTicket[tk], "|"), text)
		}
	}
	return f.String(), s.String(), faults
}

// sparedEntry is a spared file and the ticket that moves it: "path=#N", or a bare path, which the
// row's own ticket moves.
func sparedEntry(e, row string) (path, ticket string) {
	if p, tk, ok := strings.Cut(e, "="); ok {
		return p, tk
	}
	return e, row
}

// between is the text of s between begin and end, and whether both are there once, in order.
func between(s, begin, end string) (string, bool) {
	if strings.Count(s, begin) != 1 || strings.Count(s, end) != 1 {
		return "", false
	}
	_, rest, _ := strings.Cut(s, begin)
	in, _, ok := strings.Cut(rest, end)
	return in, ok
}

// sparedFaults is each spared file that is gone or no longer calls what its row forbids: its
// name goes from the list.
func sparedFaults(rows []usesRow, tree map[string]treeFile) []string {
	var out []string
	for _, r := range rows {
		if r.section != "calls" {
			continue
		}
		re, err := regexp.Compile(strings.TrimSuffix(strings.TrimPrefix(r.field["forbid"], "^"), "$") + `\(`)
		if err != nil {
			continue
		}
		for e := range strings.FieldsSeq(r.field["spared"]) {
			p, _ := sparedEntry(e, "")
			if f, ok := tree[p]; !ok || !re.Match(f.Data) {
				out = append(out, fmt.Sprintf("calls row %s spares %s, which makes no such call now: take it off spared", r.field["pick"], p))
			}
		}
	}
	return out
}

// #3861, arch.shared.8: the forbidigo rows for a register pick's calls, and the exclusions that
// spare its owner and the files still on the call, are rendered from .gragas/uses.yaml's calls
// and nowhere written by hand; a spared file that no longer calls is red, so the list only falls.
//
// What it costs when this fails: a ban is edited in one place and not the other, or a file
// moved onto the pick stays spared and the next call written there passes.
func TestTheSharedCallsAreRenderedFromTheRegister(t *testing.T) {
	t.Parallel()
	tree, err := treeOnce()
	if err != nil {
		t.Fatal(err)
	}
	rows, err := usesRows(string(tree[".gragas/uses.yaml"].Data))
	if err != nil {
		t.Fatalf(".gragas/uses.yaml: %v", err)
	}
	if !slices.ContainsFunc(rows, func(r usesRow) bool { return r.section == "calls" }) {
		t.Fatal(".gragas/uses.yaml: no calls row read")
	}
	forbid, spared, faults := renderCalls(rows)
	for _, f := range faults {
		t.Error(f)
	}
	lint := string(tree[".golangci.yml"].Data)
	if got, ok := between(lint, callsBegin, callsEnd); !ok || got != forbid {
		t.Errorf(".golangci.yml's shared-calls slot is not the render of .gragas/uses.yaml's calls; between its markers write:\n%s", forbid)
	}
	if got, ok := between(lint, sparedBegin, sparedEnd); !ok || got != spared {
		t.Errorf(".golangci.yml's shared-calls spared block is not the render of .gragas/uses.yaml's calls; between\n%s%swrite:\n%s", sparedBegin, sparedEnd, spared)
	}
	for _, f := range sparedFaults(rows, tree) {
		t.Error(f)
	}

	// Planted: a calls row no rendered row holds, a row with no ticket, and a spared file that
	// no longer calls.
	plant := usesRow{section: "calls", field: map[string]string{"pick": "planted", "forbid": `^os\.Planted$`, "why": "w", "instead": "i", "owner": `_test\.go$`, "owner_why": "o", "spared": "internal/plant/gone.go", "ticket": "#1"}}
	if f, _, _ := renderCalls(append(slices.Clone(rows), plant)); f == forbid || !strings.Contains(f, `^os\.Planted$`) {
		t.Error("a planted calls row changed nothing in the render")
	}
	noTicket := usesRow{section: "calls", field: map[string]string{"pick": "planted", "forbid": "^x$", "why": "w", "instead": "i", "owner": "o", "owner_why": "o"}}
	if _, _, f := renderCalls([]usesRow{noTicket}); len(f) == 0 {
		t.Error("a calls row with no ticket was rendered")
	}
	badEntry := usesRow{section: "calls", field: maps.Clone(plant.field)}
	badEntry.field["spared"] = "internal/plant/x.go=3458"
	if _, _, f := renderCalls([]usesRow{badEntry}); len(f) == 0 {
		t.Error("a spared file with a ticket that is not #N was rendered")
	}
	if f := sparedFaults([]usesRow{plant}, tree); len(f) != 1 {
		t.Errorf("a spared file that is gone was let through: %v", f)
	}
}
