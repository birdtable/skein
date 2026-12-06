package spec_test

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// port is a port a wrapper records, and sizer an optional role of it.
type (
	port  interface{ Name() string }
	sizer interface{ Size() int }
)

type plain struct{}

func (plain) Name() string { return "plain" }

type sized struct{ plain }

func (sized) Size() int { return 7 }

// recorder wraps a port with the port's own methods and nothing else.
type recorder struct{ inner port }

func (r recorder) Name() string { return r.inner.Name() }
func (r recorder) Unwrap() port { return r.inner }

// sizeRecorder wraps a port and carries the role's method too, to record it.
type sizeRecorder struct{ recorder }

func (s sizeRecorder) Size() int { return s.inner.(sizer).Size() }

// An optional role is found through every wrapper whose inner value has it,
// and found nowhere when the inner value lacks it, even through a wrapper
// that carries the role's method itself.
//
// What it costs when this fails: wrapping a runtime or a launcher to record
// its calls turns its optional roles off, or turns one on that the thing
// underneath cannot do.
func TestAnOptionalRoleIsFoundThroughUnwrap(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		x    any
		want bool
	}{
		{"the value itself", sized{}, true},
		{"one wrapper over a value with it", recorder{sized{}}, true},
		{"two wrappers over a value with it", recorder{recorder{sized{}}}, true},
		{"a recording wrapper over a value with it", sizeRecorder{recorder{sized{}}}, true},
		{"a value without it", plain{}, false},
		{"a wrapper over a value without it", recorder{plain{}}, false},
		{"a recording wrapper over a value without it", sizeRecorder{recorder{plain{}}}, false},
		{"a wrapper over nothing", recorder{}, false},
		{"nothing", nil, false},
	} {
		s, ok := spec.As[sizer](c.x)
		if ok != c.want {
			t.Errorf("%s: found %v, want %v", c.name, ok, c.want)
		}
		if ok && s.Size() != 7 {
			t.Errorf("%s: the role found answers %d, want the inner value's 7", c.name, s.Size())
		}
	}
}
