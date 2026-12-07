package process

import "errors"

// LogTail is the last n lines of the engine's log, for the door's read of
// it.
func (f *Fleets) LogTail(n int) ([]string, error) {
	if f.traces == nil {
		return nil, errors.New("this engine reads no log")
	}
	return f.traces.LogTail(n)
}
