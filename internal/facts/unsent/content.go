package unsent

// An event as its row holds it: its ids filled, and data too large for the
// row kept whole as content, found by its sha256, which the event's row
// names. Nothing of it is cut.

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Version is the schema version every event carries as v.
const Version = 1

// MaxFields is the most bytes an event's data holds in its row, and
// MaxContent the most one piece of content holds: the store's limits
// (database/store, maxFields and maxPayload).
const (
	MaxFields  = 8 << 10
	MaxContent = 64 << 20
)

// Filled is e with v, id, ts and machine set where it left them unset, its
// time in UTC. Its data is left whole.
func Filled(e spec.SpoolEvent) spec.SpoolEvent {
	if e.V == 0 {
		e.V = Version
	}
	if e.TS.IsZero() {
		e.TS = time.Now()
	}
	e.TS = e.TS.UTC()
	if e.ID == "" {
		e.ID = NewID(e.TS)
	}
	if e.Machine == "" {
		e.Machine = LocalMachine()
	}
	return e
}

// Content is e as its row is put, and the content it brings: e itself and
// none when its data fits the row, and otherwise e naming its data's digest
// and size in place of the data, and the data as content. Data past
// MaxContent is an error.
func Content(e spec.SpoolEvent) (spec.SpoolEvent, []byte, error) {
	if len(e.Data) == 0 || e.DataBlob != "" {
		return e, nil, nil
	}
	payload, err := json.Marshal(e.Data)
	if err != nil {
		return spec.SpoolEvent{}, nil, fmt.Errorf("the data of the event %s: %w", e.ID, err)
	}
	if len(payload) <= MaxFields {
		return e, nil, nil
	}
	if len(payload) > MaxContent {
		return spec.SpoolEvent{}, nil, fmt.Errorf("the event %s holds %d bytes of data, and content holds %d", e.ID, len(payload), MaxContent)
	}
	sum := sha256.Sum256(payload)
	e.Data, e.DataBlob, e.DataBytes = nil, hex.EncodeToString(sum[:]), len(payload)
	return e, payload, nil
}

// Whole is e with the data payload holds back in it, as Content took it out:
// the event a file keeps. e itself where it brings no payload.
func Whole(e spec.SpoolEvent, payload []byte) (spec.SpoolEvent, error) {
	if len(payload) == 0 {
		return e, nil
	}
	e.Data, e.DataBlob, e.DataBytes = nil, "", 0
	if err := json.Unmarshal(payload, &e.Data); err != nil {
		return spec.SpoolEvent{}, fmt.Errorf("the data of the event %s: %w", e.ID, err)
	}
	return e, nil
}

// NewID is a new event id: a ULID of t, which sorts by time, t before
// 1970 taken as 1970.
func NewID(t time.Time) string {
	if t.Before(time.UnixMilli(0)) {
		t = time.UnixMilli(0)
	}
	return ulid.MustNew(ulid.Timestamp(t), rand.Reader).String()
}

// LocalMachine is this machine's name on an event that names none: its host
// name up to the first dot, lower case, "local" when it has none. The index
// spells it the same way (index.MachineName).
func LocalMachine() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "local"
	}
	if i := strings.IndexByte(h, '.'); i > 0 {
		h = h[:i]
	}
	return strings.ToLower(h)
}
