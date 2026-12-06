package contract

// The account guard's answer for a home with no reader declared (ruling
// 51, amending R4): nothing says what the account may spend, so the guard
// has nothing to weigh, and it passes saying so. It is a declared answer,
// never an unread: a reader that is declared and cannot be read still
// refuses with what it could not read.

// NoReader begins the reason of an account guard that does not apply.
const NoReader = "not applicable: no reader declared"

// NotApplicable is the account guard's pass where no reader is declared,
// why saying which: "no account switcher on this machine".
func NotApplicable(why string) Verdict {
	return Verdict{NotApplicable: true, Reason: NoReader + " (" + why + ")"}
}
