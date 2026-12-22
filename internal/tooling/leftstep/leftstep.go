// Package leftstep holds an adapter's writes to being refused for a step
// that was left behind (kernel/step).
package leftstep

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/birdtable/skein/internal/kernel/step"
)

// Context is the context of a step that was left.
func Context(t *testing.T) context.Context {
	t.Helper()
	var left context.Context
	if err := step.Run(t.Context(), step.Limits{}, func(ctx context.Context) error { left = ctx; return nil }); err != nil {
		t.Fatal(err)
	}
	return left
}

// Refused calls each named method of v with Context and zero values, and
// fails where one is missing or is not refused.
func Refused(t *testing.T, v any, methods ...string) {
	t.Helper()
	left := Context(t)
	for _, name := range methods {
		m := reflect.ValueOf(v).MethodByName(name)
		if !m.IsValid() {
			t.Errorf("%T has no %s", v, name)
			continue
		}
		in := []reflect.Value{reflect.ValueOf(left)}
		for i := 1; i < m.Type().NumIn(); i++ {
			in = append(in, reflect.Zero(m.Type().In(i)))
		}
		out := m.Call(in)
		if err, _ := reflect.TypeAssert[error](out[len(out)-1]); !errors.Is(err, step.ErrLeft) {
			t.Errorf("%T.%s for a step that was left: %v, want it refused", v, name, err)
		}
	}
}
