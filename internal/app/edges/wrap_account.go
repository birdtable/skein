package edges

import "github.com/birdtable/skein/internal/kernel/spec"

// accountEdge is the adapter an account call is recorded under:
// skein.edge.account.<op>.
const accountEdge = "account"

// WrapAccount is a with every read made through rec, one edge event a call,
// and l, the account adapter's row of the table of edges, which its
// wiring in cmd/skein gives, registered in Linked. Reading and Basis read
// the adapter's files and are recorded; Classes is the reader's own list,
// no outside call, and passes through unrecorded. It holds nothing of its
// own and changes no argument and no result. Every Wrap takes the adapter
// first, then the Recorder, then what cmd/skein supplies; it is an error
// only where Register refuses l, a link that conflicts with one held.
func WrapAccount(a spec.Accounts, rec *Recorder, l Link) (spec.Accounts, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return wrappedAccount{rec: rec, a: a}, nil
}

type wrappedAccount struct {
	rec *Recorder
	a   spec.Accounts
}

// Reading is the account adapter's, recorded as skein.edge.account.reading.
func (w wrappedAccount) Reading(label string) (out spec.Quota, err error) {
	err = w.rec.Call(accountEdge, "reading", label, func() (Sent, error) {
		out, err = w.a.Reading(label)
		return Sent{}, err
	})
	return out, err
}

// Basis is the account adapter's, recorded as skein.edge.account.basis.
func (w wrappedAccount) Basis(session string) (out spec.Basis, err error) {
	err = w.rec.Call(accountEdge, "basis", session, func() (Sent, error) {
		out, err = w.a.Basis(session)
		return Sent{}, err
	})
	return out, err
}

// Movable is the account adapter's, recorded as skein.edge.account.movable.
func (w wrappedAccount) Movable(label string) (others []spec.Quota, switched bool, err error) {
	err = w.rec.Call(accountEdge, "movable", label, func() (Sent, error) {
		others, switched, err = w.a.Movable(label)
		return Sent{}, err
	})
	return others, switched, err
}

// Classes is the account adapter's, not recorded: it reads nothing outside.
func (w wrappedAccount) Classes() []spec.Class { return w.a.Classes() }
