// Package oskeychain is the one place skein reads or writes a secret: the
// operating system's keychain, through go-keyring's library, never a file
// and never a program skein runs itself (R6, R8). A platform with no
// keychain answers ErrUnavailable and nothing is written anywhere else.
package oskeychain

import (
	"errors"
	"fmt"

	"github.com/zalando/go-keyring"
)

// The two ways a call is refused. Neither carries a value, a name or the
// library's own text, which may echo what the keychain was asked.
var (
	// ErrNotFound is a Get or Delete of a name the keychain holds nothing for.
	ErrNotFound = errors.New("oskeychain: no secret under that name")
	// ErrUnavailable is a platform or session with no keychain to ask: no
	// service on the bus, a locked or missing store. There is no fallback.
	ErrUnavailable = errors.New("oskeychain: the OS keychain is unavailable")
)

// A Store keeps secrets by service and name. Keychain is the real one and
// Fake the in-memory one a test hands in.
type Store interface {
	Set(service, name, value string) error
	Get(service, name string) (string, error)
	Delete(service, name string) error
}

// Keychain is the OS's own store.
type Keychain struct{}

// Set stores value under service and name.
func (Keychain) Set(service, name, value string) error {
	return refuse("set", keyring.Set(service, name, value))
}

// Get is the value under service and name. The value is returned and never
// logged.
func (Keychain) Get(service, name string) (string, error) {
	v, err := keyring.Get(service, name)
	if err != nil {
		return "", refuse("get", err)
	}
	return v, nil
}

// Delete removes the secret under service and name.
func (Keychain) Delete(service, name string) error {
	return refuse("delete", keyring.Delete(service, name))
}

// errMissing is the Fake's own not-found, which refuse reads as the library's.
var errMissing = errors.New("missing")

// refuse is err as this package's own, with the library's text left out.
func refuse(op string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, keyring.ErrNotFound), errors.Is(err, errMissing):
		return fmt.Errorf("%s: %w", op, ErrNotFound)
	default:
		return fmt.Errorf("%s: %w", op, ErrUnavailable)
	}
}
