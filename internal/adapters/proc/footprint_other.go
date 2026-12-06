//go:build !darwin && !linux && !windows

package proc

import "errors"

// Footprint is unread on a system skein does not ship for.
func Footprint(int) (int64, error) { return 0, errors.New("no footprint on this system") }
