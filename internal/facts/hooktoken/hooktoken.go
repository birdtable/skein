// Package hooktoken is the token a session's http hook proves itself with:
// who the session is, signed under a key skein keeps in its state folder.
// A token is not stored, so it outlives a restart of the Engine, and who is
// calling is read from it and never from what the caller says. It holds no
// secret of anyone's: a process of this account can read the key, as it can
// open the Engine's socket, and no other account can.
package hooktoken

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/birdtable/go-files/trust"
	fwrite "github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Prefix starts every token, so redaction knows one wherever it is printed
// (kernel/redact's skein-hook-token).
const Prefix = "skeinhook_"

// keyFile is the key's file in the Engine's folder of skein's state folder,
// and keySize its bytes.
const (
	keyFile = "hook.key"
	keySize = 32
)

// ErrToken is a token this key did not sign, or that names no session.
var ErrToken = errors.New("not a hook token of this Engine")

// Key is the key under the state folder state, made where there is none:
// 0600 in a folder no other account may enter. It is made once: of two that
// make it at the same time, one's is kept and both are given it, so no token
// is signed under a key that is then written over.
func Key(state string) ([]byte, error) {
	key, err := ReadKey(state)
	if !errors.Is(err, fs.ErrNotExist) {
		return key, err
	}
	dir := filepath.Join(state, spec.EngineSocketFolder)
	root, err := trust.MkdirPrivate(dir, trust.Who{})
	if err != nil {
		return nil, fmt.Errorf("the folder of the hook's key %s: %w", dir, err)
	}
	defer root.Close() //nolint:errcheck // read through, nothing to flush
	key = make([]byte, keySize)
	_, _ = rand.Read(key) // crypto/rand.Read does not fail
	made := keyFile + "." + rand.Text()
	if err := fwrite.File(filepath.Join(dir, made), key, fwrite.Mode(0o600)); err != nil {
		return nil, fmt.Errorf("the hook's key: %w", err)
	}
	err = root.Link(made, keyFile) // whole or not at all, and never over one that is there
	if rerr := root.Remove(made); rerr != nil && err == nil {
		err = rerr
	}
	if err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, fmt.Errorf("the hook's key: %w", err)
	}
	return ReadKey(state)
}

// ReadKey is the key under state, fs.ErrNotExist where none was made: a file
// this account owns, which no other may read or write.
func ReadKey(state string) ([]byte, error) {
	me, err := trust.Account()
	if err != nil {
		return nil, fmt.Errorf("the hook's key: the account this runs as can't be read: %w", err)
	}
	file := filepath.Join(state, spec.EngineSocketFolder, keyFile)
	key, err := trust.ReadOwned(file, me, true, keySize+1)
	if err != nil {
		return nil, fmt.Errorf("the hook's key %s: %w", file, err)
	}
	if len(key) != keySize {
		return nil, fmt.Errorf("the hook's key %s holds %d bytes, not %d", file, len(key), keySize)
	}
	return key, nil
}

// Mint is the token of the session c, signed under key. The process c names
// is left out: a token is made before the session's process is.
func Mint(key []byte, c spec.HookCaller) (string, error) {
	if c.Project == "" || c.Agent == "" || c.StartID == "" {
		return "", fmt.Errorf("%w: a token names its fleet, agent and start", ErrToken)
	}
	c.PID = 0
	body, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	said := base64.RawURLEncoding.EncodeToString(body)
	return Prefix + said + "." + base64.RawURLEncoding.EncodeToString(sign(key, said)), nil
}

// Caller is the session token was minted for under key, ErrToken for a
// token it did not sign. The signature is compared in constant time, before
// anything in the token is read.
func Caller(key []byte, token string) (spec.HookCaller, error) {
	rest, ok := strings.CutPrefix(token, Prefix)
	said, sum, cut := strings.Cut(rest, ".")
	got, err := base64.RawURLEncoding.DecodeString(sum)
	if !ok || !cut || err != nil || len(key) != keySize || !hmac.Equal(got, sign(key, said)) {
		return spec.HookCaller{}, ErrToken
	}
	var c spec.HookCaller
	body, err := base64.RawURLEncoding.DecodeString(said)
	if err != nil || json.Unmarshal(body, &c) != nil || c.Project == "" || c.Agent == "" {
		return spec.HookCaller{}, ErrToken
	}
	return c, nil
}

// sign is the MAC of said under key.
func sign(key []byte, said string) []byte {
	m := hmac.New(sha256.New, key)
	_, _ = m.Write([]byte(said)) // a hash's Write does not fail
	return m.Sum(nil)
}
