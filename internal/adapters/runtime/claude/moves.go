package claude

// Claude's answer to "This session belongs to another account". When the
// machine's login changes under a running session (an account switch, as
// cswap makes), Claude 2.1.340 holds the session at a dialog until a person
// chooses, and keeps "Continue, and don't ask again for A → B" as
// approvedAccountMoves["login:<account>:<org>>login:<account>:<org>"] = true
// in the home's .claude.json. Claude lists the logins a home has seen in
// knownAccounts: each account, by its id, with its organizations. skein
// approves every ordered pair of them before a start, so a switch between
// accounts the home has known moves its sessions on without a dialog.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/kernel/step"
)

// ApproveMoves approves, in h's .claude.json, each move between two logins
// the home has known that it has not approved yet, and says how many it
// approved. It writes through replaceGlobal, as Trust does, and changes no
// other key; a home that has known fewer than two logins is left as it is.
func ApproveMoves(h Home) (int, error) {
	n := 0
	err := replaceGlobal(h, "approved its account moves", func(b []byte) ([]byte, bool, error) {
		out, added, err := withMoves(b)
		n = added
		return out, added > 0, err
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// UnapprovedMoves is how many moves ApproveMoves would approve in h, 0 where
// the file can't be read or holds none to approve.
func UnapprovedMoves(h Home) int {
	path, err := GlobalFile(h)
	if err != nil {
		return 0
	}
	if path, err = resolveGlobal(path); err != nil {
		return 0
	}
	b, err := readCapped(path)
	if err != nil {
		return 0
	}
	_, n, err := withMoves(b)
	if err != nil {
		return 0
	}
	return n
}

// withMoves is b, a .claude.json (nil is none yet), with every move between
// its known logins approved, and how many it approved.
func withMoves(b []byte) (out []byte, added int, err error) {
	top, err := globalObject(b)
	if err != nil {
		return nil, 0, err
	}
	logins, err := knownLogins(top["knownAccounts"])
	if err != nil || len(logins) < 2 {
		return b, 0, err
	}
	moves := map[string]json.RawMessage{}
	if raw, ok := top["approvedAccountMoves"]; ok {
		if err := json.Unmarshal(raw, &moves); err != nil || moves == nil {
			return nil, 0, errors.New("has an approvedAccountMoves entry that is not an object, so it is left as it is")
		}
	}
	for _, from := range logins {
		for _, to := range logins {
			k := from + ">" + to
			if from == to || string(moves[k]) == "true" {
				continue
			}
			moves[k] = json.RawMessage("true")
			added++
		}
	}
	if added == 0 {
		return b, 0, nil
	}
	if top["approvedAccountMoves"], err = json.Marshal(moves); err != nil {
		return nil, 0, err
	}
	out, err = json.MarshalIndent(top, "", "  ")
	return append(out, '\n'), added, err
}

// knownLogins is each login of knownAccounts, "login:<account>:<org>", in
// order; none where it is absent.
func knownLogins(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var known map[string]struct {
		Organizations map[string]json.RawMessage `json:"organizations"`
	}
	if err := json.Unmarshal(raw, &known); err != nil {
		return nil, fmt.Errorf("has a knownAccounts entry Claude did not write, so it is left as it is: %w", err)
	}
	var out []string
	for account, a := range known {
		for org := range a.Organizations {
			out = append(out, "login:"+account+":"+org)
		}
	}
	slices.Sort(out)
	return out, nil
}

// ApproveMoves is ApproveMoves in the home labelled label, 0 where no home
// has that label. It is spec.MoveApprover, and an act of ctx's step.
func (c *Claude) ApproveMoves(ctx context.Context, label string) (n int, err error) {
	err = step.Act(ctx, func(_ context.Context) error {
		n, err = c.approveMoves(label)
		return err
	})
	return n, err
}

func (c *Claude) approveMoves(label string) (int, error) {
	for _, h := range c.Homes {
		if h.Label == label {
			return ApproveMoves(h)
		}
	}
	return 0, nil
}

// UnapprovedMoves is UnapprovedMoves for the home labelled label. It is
// spec.MoveApprover.
func (c *Claude) UnapprovedMoves(_ context.Context, label string) int {
	for _, h := range c.Homes {
		if h.Label == label {
			return UnapprovedMoves(h)
		}
	}
	return 0
}
