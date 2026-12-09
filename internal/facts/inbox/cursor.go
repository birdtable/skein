package inbox

import "github.com/birdtable/skein/internal/kernel/paths"

// The delivery cursor has two marks, each a note's mark in the Store.
// TakeTo takes the notes up to its mark once the agent has read them (the
// acknowledgement); Handed marks them handed out before the wake that
// carries them is written. A note handed out and not taken was given out
// and never confirmed: a crash between the two. It is delivered again,
// marked redelivered, and never lost, since only the take, the one that
// hides a note, comes after the delivery.

// Handed records that the notes up to mark, from Held, are about to be
// delivered. Call it before the wake is written and TakeTo after. A mark
// below the one recorded changes nothing.
func Handed(d paths.Dirs, project, agent string, mark int) error {
	s := store()
	return s.Handed(d, project, agent, mark)
}
