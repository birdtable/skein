package claude

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// knownTwo is a .claude.json whose home has seen two accounts, one in two
// organizations, and has approved one move already, beside keys of its own.
const knownTwo = `{"numStartups": 41, "bigNumber": 12345678901234567890,
 "knownAccounts": {"00000000-0000-4000-8000-000000000001": {"emailAddress": "alex@example.com", "organizations": {"00000000-0000-4000-8000-0000000000a1": "alex@example.com"}},
                   "00000000-0000-4000-8000-000000000002": {"emailAddress": "sam@example.com", "organizations": {"00000000-0000-4000-8000-0000000000a2": "acme", "00000000-0000-4000-8000-0000000000a3": "acme labs"}}},
 "approvedAccountMoves": {"login:00000000-0000-4000-8000-000000000001:00000000-0000-4000-8000-0000000000a1>login:00000000-0000-4000-8000-000000000002:00000000-0000-4000-8000-0000000000a2": true}}`

// An account switch on the machine (cswap) left every running session at
// "This session belongs to another account" until a person answered it.
// Claude keeps that dialog's "Continue, and don't ask again for A → B" as
// approvedAccountMoves["login:<account>:<org>>login:<account>:<org>"] in the
// home's .claude.json. ApproveMoves sets it for every ordered pair of the
// logins the home has known, so a session started as one goes on as another
// with no dialog, and keeps every other key as written. A second run writes
// nothing, and a home that has known one login, or none, is left as it is.
//
// What it costs when this fails: each switch freezes every agent of every
// fleet at a dialog only a person answers.
func TestApproveMovesSetsEveryPairOfTheHomesLogins(t *testing.T) {
	t.Parallel()
	h, path := homeWith(t, knownTwo)
	n, err := ApproveMoves(h)
	if err != nil || n != 5 {
		t.Fatalf("approved %d, %v: want the 5 moves of 3 logins not approved yet", n, err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		NumStartups int                        `json:"numStartups"`
		Big         json.Number                `json:"bigNumber"`
		Moves       map[string]bool            `json:"approvedAccountMoves"`
		Known       map[string]json.RawMessage `json:"knownAccounts"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got.NumStartups != 41 || got.Big.String() != "12345678901234567890" || len(got.Known) != 2 {
		t.Errorf("other keys moved: %s", b)
	}
	logins := []string{
		"login:00000000-0000-4000-8000-000000000001:00000000-0000-4000-8000-0000000000a1",
		"login:00000000-0000-4000-8000-000000000002:00000000-0000-4000-8000-0000000000a2",
		"login:00000000-0000-4000-8000-000000000002:00000000-0000-4000-8000-0000000000a3",
	}
	var want []string
	for _, a := range logins {
		for _, b := range logins {
			if a != b {
				want = append(want, a+">"+b)
			}
		}
	}
	for _, k := range want {
		if !got.Moves[k] {
			t.Errorf("not approved: %s", k)
		}
	}
	if len(got.Moves) != len(want) {
		t.Errorf("approved %d moves, want %d", len(got.Moves), len(want))
	}
	if n, err := ApproveMoves(h); n != 0 || err != nil {
		t.Errorf("a second run approved %d, %v", n, err)
	}
	if got, _ := os.ReadFile(path); !slices.Equal(got, b) {
		t.Error("a second run rewrote the file")
	}

	for name, body := range map[string]string{
		"one login": `{"knownAccounts": {"00000000-0000-4000-8000-000000000001": {"organizations": {"00000000-0000-4000-8000-0000000000a1": "x"}}}}`,
		"none":      `{"numStartups": 1}`,
		"no file":   "",
	} {
		h, path := homeWith(t, body)
		if n, err := ApproveMoves(h); n != 0 || err != nil {
			t.Errorf("%s: approved %d, %v", name, n, err)
		}
		if got, _ := os.ReadFile(path); string(got) != body {
			t.Errorf("%s: the file changed: %s", name, got)
		}
	}
	if n, err := ApproveMoves(mustHome(t, `[1, 2]`)); n != 0 || err == nil {
		t.Errorf("a file that is not Claude's object is refused by name: %d, %v", n, err)
	}
}

func mustHome(t *testing.T, body string) Home {
	t.Helper()
	h, _ := homeWith(t, body)
	return h
}
