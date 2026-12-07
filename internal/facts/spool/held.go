package spool

import "bytes"

// Held is e as the line Append writes of it holds it: v, id, ts and machine
// filled when unset, and long strings of its data cut to fit. A writer that
// keeps an event somewhere besides the spool appends and keeps what Held
// returns, so the two say the same.
func Held(e Event) (Event, error) {
	line, err := Encode(filled(e))
	if err != nil {
		return Event{}, err
	}
	return Parse(bytes.TrimSuffix(line, []byte("\n")))
}
