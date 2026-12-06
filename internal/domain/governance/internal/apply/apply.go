// Package apply turns a value into the form a content class stores it in:
// full keeps the bytes, redacted runs
// the kernel's secret rules over them, hash keeps a salted digest, and
// pointer keeps a reference the caller supplies and none of the content.
// It is pure except for redact's own rules: the salt is an argument.
package apply

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/birdtable/skein/internal/domain/governance/contract"
	"github.com/birdtable/skein/internal/kernel/redact"
)

// Apply is value as class c stores it. salt keys the hash class, so the
// same value gives the same digest under one salt and another under a
// different one; ref is what the pointer class stores instead of the value.
// A class that is not one of the four is an error, never kept as Full.
func Apply(c contract.Class, value, salt []byte, ref string) (string, error) {
	switch c {
	case contract.Full:
		return string(value), nil
	case contract.Redacted:
		return redact.Shapes().String(string(value)), nil
	case contract.Hash:
		// HMAC-SHA256 is a sha256 keyed by the salt, which a bare
		// salt+value concatenation is not: no salt/value split collides.
		m := hmac.New(sha256.New, salt)
		m.Write(value)
		return hex.EncodeToString(m.Sum(nil)), nil
	case contract.Pointer:
		return ref, nil
	}
	return "", fmt.Errorf("cannot apply %s: not one of the four classes", c)
}
