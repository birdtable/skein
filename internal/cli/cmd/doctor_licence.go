package cmd

import (
	"fmt"

	"github.com/birdtable/skein/internal/adapters/account"
)

// defaultFeatures is what the default home holds, nil when there is none
// among homes or it could not be read (R5): no home is compared with it.
func defaultFeatures(homes []account.Home) *account.Features {
	for _, h := range homes {
		if h.Source == account.FromDefault && h.Err == nil {
			f := account.ReadFeatures(h.Dir)
			return &f
		}
	}
	return nil
}

// licenceNotes are what differs on a home that is not the default:
// an organisation's policy file it holds, by the file's name alone (R6), and
// what the default has that it lacks. Warnings, and nothing is written.
func licenceNotes(h account.Home, def *account.Features) []string {
	if h.Source == account.FromDefault || h.Err != nil {
		return nil
	}
	var out []string
	switch has, unread := account.HasPolicy(h.Dir); {
	case has:
		out = append(out, fmt.Sprintf("%s: an organisation's policy applies (%s)", h.Label, account.PolicyFile))
	case unread != "":
		out = append(out, fmt.Sprintf("%s: %s was not read: %s", h.Label, account.PolicyFile, unread))
	}
	if def != nil {
		out = append(out, account.Differs(h.Label, *def, account.ReadFeatures(h.Dir))...)
	}
	return out
}
