package words

import "fmt"

// LedgerTombstone is the action word of the ledger line that records an
// erasure (12.7): every line skein writes is a ledger line, a tombstone
// included, and LedgerKinds lists it.
const LedgerTombstone = "tombstone"

// A TombstoneWhy is why a tombstone erased what it names, as the record
// stores it (12.2 tombstones.why): a code, never text.
type TombstoneWhy string

// The codes.
const (
	// WhyErasureRequest is a person's request to erase what names them.
	WhyErasureRequest TombstoneWhy = "erasure_request"
	// WhyRetention is the end of the time the record keeps it.
	WhyRetention TombstoneWhy = "retention"
	// WhyClassChange is a change of its data class that the record may not keep.
	WhyClassChange TombstoneWhy = "class_change"
)

// TombstoneWhys are all of them.
func TombstoneWhys() []TombstoneWhy {
	return []TombstoneWhy{WhyErasureRequest, WhyRetention, WhyClassChange}
}

// ParseTombstoneWhy is the code s names, and refuses one that is not
// listed, so a writer never stores free text as a why.
func ParseTombstoneWhy(s string) (TombstoneWhy, error) {
	for _, w := range TombstoneWhys() {
		if string(w) == s {
			return w, nil
		}
	}
	return "", fmt.Errorf("%q is not a tombstone's why: want one of %v", s, TombstoneWhys())
}
