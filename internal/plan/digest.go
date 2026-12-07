package plan

import (
	"crypto/sha256"
	"encoding/hex"
)

// Digest is p's actions, each its agent and what it does, in order, as a
// hash: what a caller was shown, which the worker's plan must match to be
// applied. A reason is left out, since it carries times and queue places
// that move while the plan is the same.
func (p Plan) Digest() string {
	h := sha256.New()
	for _, a := range p.Actions {
		_, _ = h.Write([]byte(a.Agent + "\x00" + a.Do + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil))
}
