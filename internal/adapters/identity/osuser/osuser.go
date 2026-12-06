// Package osuser is the Identity of one machine: the principal is the OS
// account. Current is the account this process runs as, from go-files'
// trust, and Peer the account at the other end of a local connection, as
// the kernel recorded it when that end connected, through go-socket's peer:
// never a name the caller sends, and never read here. An account is a
// string as both write it, uid:<n> on Unix and the SID on Windows, so
// nothing compares a numeric uid, which Windows gives as -1 for every
// account, and no user is looked up by name, since a host whose user
// lookups fail must keep its commands. Roles come from the role table the
// caller hands in, by account. osuser signs nobody in and holds no token.
package osuser

import (
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/birdtable/go-files/trust"
	"github.com/birdtable/go-socket/peer"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ErrNoTokens is a token asked of osuser, which has none: the OS account
// is the principal, signed in by the OS.
var ErrNoTokens = fmt.Errorf("osuser signs nobody in and holds no token: the OS account is the principal: %w", errors.ErrUnsupported)

// An OSUser is the Identity of this machine's OS accounts.
type OSUser struct {
	// roles is the roles of an account.
	roles func(account string) []spec.Role
	// me is go-files' trust.Account, handed in by tests.
	me func() (string, error)
	// peerOf is go-socket's peer.PeerOf, handed in by tests.
	peerOf func(net.Conn) (peer.Peer, error)
}

var _ spec.Identity = (*OSUser)(nil)

// New is the Identity of this machine's accounts, each holding the roles
// roles gives it.
func New(roles func(account string) []spec.Role) *OSUser {
	return &OSUser{roles: roles, me: trust.Account, peerOf: peer.PeerOf}
}

// sidPrefix starts every Windows account's SID.
const sidPrefix = "S-1-"

// isAccount is whether acct is an account as peer and trust write one: a
// Unix uid as uid:<n>, or a Windows SID. Anything else, -1 and uid:-1
// among them, is nobody's.
func isAccount(acct string) bool {
	if _, ok := (peer.Peer{User: acct}).UID(); ok {
		return true
	}
	return strings.HasPrefix(acct, sidPrefix) && len(acct) > len(sidPrefix)
}

// principal is the principal of acct, with its roles, or nobody, the zero
// Principal, where acct is no account.
func (o *OSUser) principal(acct string) spec.Principal {
	if !isAccount(acct) {
		return spec.Principal{}
	}
	return spec.Principal{ID: acct, Roles: o.roles(acct)}
}

// Current is the OS account this process runs as, with its roles; nobody,
// the zero Principal, where the account can't be read.
func (o *OSUser) Current() spec.Principal {
	acct, err := o.me()
	if err != nil {
		return spec.Principal{}
	}
	return o.principal(acct)
}

// Peer is the OS account at the other end of c, as the kernel recorded it
// when that end connected, with its roles. Nothing c carries is read. A
// connection whose peer this system can't name is refused with peer's
// error, which wraps errors.ErrUnsupported, and never answered as the
// current user.
func (o *OSUser) Peer(c net.Conn) (spec.Principal, error) {
	p, err := o.peerOf(c)
	if err != nil {
		return spec.Principal{}, fmt.Errorf("who called can't be read: %w", err)
	}
	q := o.principal(p.User)
	if q.ID == "" {
		return spec.Principal{}, fmt.Errorf("the peer's account %q is no account", p.User)
	}
	return q, nil
}

// Roles is the roles p holds: those of its account, none for nobody.
func (o *OSUser) Roles(p spec.Principal) []spec.Role {
	return o.principal(p.ID).Roles
}

// Verify is ErrNoTokens: osuser holds no token.
func (*OSUser) Verify(spec.Token) (spec.Principal, error) { return spec.Principal{}, ErrNoTokens }

// DeviceSignIn is ErrNoTokens: the OS signs its users in.
func (*OSUser) DeviceSignIn(string) (spec.Token, error) { return "", ErrNoTokens }
