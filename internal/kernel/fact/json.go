package fact

import (
	"encoding/json"
	"fmt"
)

// fileJSON is a FileID as it crosses a socket: its head too, which Matches
// reads, so a file that grew still matches on the other side.
type fileJSON struct {
	Machine string `json:"machine"`
	Dev     uint64 `json:"dev,omitempty"`
	Ino     uint64 `json:"ino"`
	Size    int64  `json:"size"`
	HeadLen int    `json:"head_len"`
	HeadSum []byte `json:"head_sum"`
	Kind    string `json:"kind,omitempty"`
	Head    []byte `json:"head,omitempty"`
}

// MarshalJSON is id with its head.
func (id FileID) MarshalJSON() ([]byte, error) {
	return json.Marshal(fileJSON{Machine: id.Machine, Dev: id.Dev, Ino: id.Ino, Size: id.Size, HeadLen: id.HeadLen,
		HeadSum: id.HeadSum[:], Kind: id.Kind, Head: id.head})
}

// UnmarshalJSON is the FileID MarshalJSON wrote; a digest that is not 32
// bytes is refused.
func (id *FileID) UnmarshalJSON(b []byte) error {
	var j fileJSON
	if err := json.Unmarshal(b, &j); err != nil {
		return err
	}
	if len(j.HeadSum) != len(id.HeadSum) {
		return fmt.Errorf("a file's head digest is %d bytes, not %d", len(j.HeadSum), len(id.HeadSum))
	}
	*id = FileID{Machine: j.Machine, Dev: j.Dev, Ino: j.Ino, Size: j.Size, HeadLen: j.HeadLen, Kind: j.Kind, head: j.Head}
	copy(id.HeadSum[:], j.HeadSum)
	return nil
}
