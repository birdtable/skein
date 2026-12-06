package spec

import "errors"

// ErrNotYet is what an adapter returns for a call nothing answers: the
// call is declared. A store that
// answers nil for such a call has said it did the work (NotYet in the Store
// suite holds it).
var ErrNotYet = errors.New("not built")
