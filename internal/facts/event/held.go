package event

import "bytes"

// Held is e as its encoded line holds it: v, id, ts and machine filled when
// unset, and long strings of its data cut to fit MaxLine.
func Held(e Event) (Event, error) {
	line, err := Encode(filled(e))
	if err != nil {
		return Event{}, err
	}
	return Parse(bytes.TrimSuffix(line, []byte("\n")))
}
