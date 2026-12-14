package proc

import (
	"crypto/sha256"
	"testing"
)

// This process's own CPU time is read, and a later reading never gives
// less: what a worker's round subtracts is its own CPU, never negative.
//
// What it costs when this fails: every round's CPU reads unread in skein
// engine --json, or a round's cost goes below zero.
func TestTheProcessReadsItsOwnCPU(t *testing.T) {
	t.Parallel()
	first, err := OwnCPU()
	if err != nil {
		t.Fatalf("this process's CPU time: %v", err)
	}
	sum := sha256.Sum256(nil)
	for range 20000 {
		sum = sha256.Sum256(sum[:])
	}
	then, err := OwnCPU()
	if err != nil || then < first || first <= 0 {
		t.Errorf("read %v, then %v (%v); want a positive time that does not fall", first, then, err)
	}
}
