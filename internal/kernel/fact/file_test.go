package fact

import (
	"bytes"
	"testing"
)

// Identify keys a file by the dev and ino its caller read and by its head,
// so two files with equal bytes digest alike and are told apart only by
// what the system calls them (#3458, #3550).
//
// What it costs when this fails: the index reads one transcript twice under
// two keys, or reads on in one file from the offset another left.
func TestIdentifyKeepsTheSystemsKeyAndDigestsTheHead(t *testing.T) {
	t.Parallel()
	body := []byte("one line\n")
	a, err := Identify(1, 10, bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	b, err := Identify(1, 11, bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	if a.Dev != 1 || a.Ino != 10 || a.Size != int64(len(body)) || a.HeadLen != len(body) {
		t.Errorf("%+v", a)
	}
	if a.HeadSum != b.HeadSum || a.Ino == b.Ino {
		t.Errorf("equal bytes under two keys: %+v %+v", a, b)
	}
	if _, err := Identify(1, 10, bytes.NewReader(body[:3]), int64(len(body))); err == nil {
		t.Error("a file shorter than its size says was keyed")
	}
}
