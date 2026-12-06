package spec

import "reflect"

// maxUnwrap bounds how many wrappers As looks through, so a wrapper that
// unwraps to itself ends the search instead of looping.
const maxUnwrap = 32

// As is x as role T, through any wrapper: x itself where it is T and wraps
// nothing, else the first value below it, through each Unwrap, that is T,
// and false where none is. A wrapper that carries T's methods itself, to
// record them, is T only where a value below it is, so wrapping never
// turns a role on or off. An Unwrap is a method of no arguments with one
// result, whatever its type: each port's wrapper unwraps to its own port.
func As[T any](x any) (T, bool) {
	var none T
	for i := 0; x != nil && i < maxUnwrap; i++ {
		inner, wraps := unwrapAny(x)
		if t, ok := x.(T); ok {
			if !wraps {
				return t, true
			}
			if _, below := As[T](inner); below {
				return t, true
			}
			return none, false
		}
		if !wraps {
			break
		}
		x = inner
	}
	return none, false
}

// unwrapAny is what x's Unwrap returns, nil where that is a nil value, and
// false where x has no Unwrap of no arguments and one result.
func unwrapAny(x any) (any, bool) {
	m := reflect.ValueOf(x).MethodByName("Unwrap")
	if !m.IsValid() || m.Type().NumIn() != 0 || m.Type().NumOut() != 1 {
		return nil, false
	}
	out := m.Call(nil)[0]
	if nilable(out.Kind()) && out.IsNil() {
		return nil, true
	}
	return out.Interface(), true
}

// nilable is whether a value of kind k can be nil, which IsNil asks.
func nilable(k reflect.Kind) bool {
	return k == reflect.Interface || k == reflect.Pointer || k == reflect.Map ||
		k == reflect.Slice || k == reflect.Func || k == reflect.Chan
}
