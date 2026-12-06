package read

// Parsed is how many transcript bytes r has parsed: the reader's work,
// counted, for the tests that hold it.
func (r *Reader) Parsed() int64 { return r.tx.Parsed() }
