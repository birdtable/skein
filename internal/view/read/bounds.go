package read

import "fmt"

// The refusals of a request past a route's bounds (api.Bounds). Each is a
// bad request, so the server answers it with 400, and the server names
// which with the Error's code.
var (
	ErrWindowCap = fmt.Errorf("%w: past the window cap", ErrBadRequest)
	ErrPageLimit = fmt.Errorf("%w: past the page limit", ErrBadRequest)
)
