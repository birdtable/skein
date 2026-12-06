// Package legacy compares the 12-hex configuration ids sessions were started
// under before the id was widened to 16. Such a session is
// compared by the 12-hex digest, which stays computable (config's
// Effective.Hash), and its config/<hash>.json stays the id of what it ran.
// Nothing is rewritten.
package legacy

import "regexp"

var idOK = regexp.MustCompile(`^[0-9a-f]{12}$`)

// Is is whether id is a legacy one, as config_versions marks it.
func Is(id string) bool { return idOK.MatchString(id) }

// Changed is whether a session started under started runs an older
// configuration than the one resolved now, whose 16-hex id is id and whose
// 12-hex digest is digest. An id that was not read is never a change (R5).
func Changed(started, id, digest string) bool {
	now := id
	if Is(started) {
		now = digest
	}
	return started != "" && now != "" && started != now
}
