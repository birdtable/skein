package spec

// The Identity slot: who is acting.
// The adapters are oidc (a shared server), osuser (one machine, one person) and a local key
// pair. A token goes to the OS keychain and never to skein's files, which hold no
// credential. Interface only.

// A Token is what a provider hands a signed-in person: opaque to the core.
type Token string

// A Role is a name a principal holds, as the server or the config grants it.
type Role string

// A Principal is who a token or the OS user stands for. The zero Principal is nobody.
type Principal struct {
	ID    string
	Roles []Role
}

// An Identity says who is acting and what they may be.
type Identity interface {
	// Verify returns the principal a token stands for, or why it stands for none.
	Verify(token Token) (Principal, error)
	// DeviceSignIn signs a person in at a provider and returns their token.
	DeviceSignIn(provider string) (Token, error)
	// Roles returns the roles a principal holds.
	Roles(principal Principal) []Role
	// Current returns the principal for the OS user.
	Current() Principal
}
