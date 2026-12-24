package github

// gh api's flags that decide whether a call writes, and how one argument of
// gh api is cut. The forge's own fence (readOnly) and the reading of an
// agent's gh (the shim) both go by these.

import (
	"slices"
	"strings"
)

// MethodFlags are gh api's flags that name the call's method.
func MethodFlags() []string { return slices.Clone(writes[:2]) }

// FieldFlags are gh api's flags that turn a call into a POST: a field or an
// input.
func FieldFlags() []string { return slices.Clone(writes[2:]) }

// ReadMethod is whether method, as a method flag gives it, only reads.
func ReadMethod(method string) bool {
	return strings.EqualFold(method, "GET") || strings.EqualFold(method, "HEAD")
}

// APIArg is a, one argument of gh api, cut into its flag and the value it
// carries with it, inline whether it carries one: --flag=value, -f=value, or
// a short flag with the value glued on (-XDELETE, -fbody=x). -i, which takes
// no value, may stand before another short flag in one argument (-iXDELETE).
func APIArg(a string) (flag, value string, inline bool) {
	for len(a) > 2 && strings.HasPrefix(a, "-i") {
		a = "-" + a[2:]
	}
	if len(a) > 2 && a[0] == '-' && a[1] != '-' {
		return a[:2], strings.TrimPrefix(a[2:], "="), true
	}
	return strings.Cut(a, "=")
}
