package spool

// A payload too large for a line: the line keeps its
// keys, and its data is kept whole as a blob, named by its sha256, in the
// machine's blob store (blob.go). The line then carries data_blob, the
// digest, and data_bytes, the blob's size, in place of data, so nothing
// of it is cut. Which events take this, and which are cut by Encode
// instead, is the caller's to say: this is the mechanism.

import (
	"encoding/json"
	"errors"
	"fmt"
)

// MaxBlob is the most a line may say its data's blob holds: the hook reads
// at most a few MiB of payload, so a size past this is no blob skein wrote.
const MaxBlob = 64 << 20

// ErrBlobSize is a blob whose size is not the one its line gives.
var ErrBlobSize = errors.New("the blob is not the size its line says")

// Blobbed is e as its line is written: e itself when it fits MaxLine
// whole, and otherwise e with its data put in b and the line carrying the
// blob's digest and size in place of it. A blob that cannot be kept is an
// error, and the caller decides whether to cut the data instead.
func Blobbed(e Event, b Blobs) (Event, error) {
	line, err := json.Marshal(e)
	if err != nil {
		return Event{}, err
	}
	if len(line)+1 <= MaxLine || len(e.Data) == 0 {
		return e, nil
	}
	payload, err := json.Marshal(e.Data)
	if err != nil {
		return Event{}, err
	}
	if len(payload) > MaxBlob {
		return Event{}, fmt.Errorf("an event of kind %q holds %d bytes of data, past a blob's %d", e.Kind, len(payload), MaxBlob)
	}
	digest, err := b.Put(payload)
	if err != nil {
		return Event{}, err
	}
	e.Data, e.DataBlob, e.DataBytes = nil, digest, len(payload)
	return e, nil
}

// DataOf is e's data: the line's own, or, for a line that keeps it as a
// blob, the blob's, read from b. A blob whose bytes do not hash to its
// name is ErrBlobCorrupt, a missing one ErrNoBlob, and one of another size
// than the line says ErrBlobSize.
func DataOf(e Event, b Blobs) (map[string]any, error) {
	if e.DataBlob == "" {
		return e.Data, nil
	}
	payload, err := b.Get(e.DataBlob)
	if err != nil {
		return nil, err
	}
	if len(payload) != e.DataBytes {
		return nil, fmt.Errorf("blob %s holds %d bytes, and its line says %d: %w", e.DataBlob, len(payload), e.DataBytes, ErrBlobSize)
	}
	var d map[string]any
	if err := json.Unmarshal(payload, &d); err != nil {
		return nil, fmt.Errorf("blob %s: %w", e.DataBlob, err)
	}
	return d, nil
}

// checkBlob is what Parse refuses in a line's blob keys: a size with no
// digest, a digest that is not a sha256, a size no blob of a line could
// have, below one byte or past MaxBlob, and data beside a blob.
func checkBlob(e Event) error {
	switch {
	case e.DataBlob == "" && e.DataBytes == 0:
		return nil
	case e.DataBlob == "":
		return fmt.Errorf("a line with data_bytes %d and no data_blob", e.DataBytes)
	case e.DataBytes < 1 || e.DataBytes > MaxBlob:
		return fmt.Errorf("data_bytes %d is no blob's size", e.DataBytes)
	case len(e.Data) > 0:
		return errors.New("a line with both data and data_blob")
	}
	_, err := Blobs{}.path(e.DataBlob)
	return err
}
