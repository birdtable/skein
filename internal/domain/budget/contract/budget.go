package contract

// A budget's verdict (D12, ruling 6): what other packages take from
// domain/budget's Verdict, the guard at a start and the lead's notice.

// A Mode is what a budget key does once the budget is spent: warn tells the
// lead, refuse stops the start.
type Mode string

// The modes.
const (
	Warn   Mode = "warn"
	Refuse Mode = "refuse"
)

// A Budget is one budget key: Limit in its unit, 0 for unset, and its Mode.
type Budget struct {
	Limit int64
	Mode  Mode
}

// A Spend is what was used against a Budget, in its unit. Unread is what
// could not be read, "" when the spend was read: an unread spend is never
// 0 (R5).
type Spend struct {
	Used   int64
	Unread string
}

// A Verdict is a budget's answer for one spend.
type Verdict string

// The verdicts. OK is under 80% or unset; Warning is from 80% (the lead is
// told once, #346); Refused is a refuse key's budget spent; Unread is an
// unread spend under warn, which goes ahead with a note; UnreadRefused is an
// unread spend under refuse, which refuses the start (R4).
const (
	OK            Verdict = "ok"
	Warning       Verdict = "warn"
	Refused       Verdict = "refuse"
	Unread        Verdict = "unread"
	UnreadRefused Verdict = "unread-refuse"
)

// Refuses is whether v stops the start.
func (v Verdict) Refuses() bool { return v == Refused || v == UnreadRefused }

// A Decision is a Verdict with the reason a person reads.
type Decision struct {
	Verdict Verdict
	Reason  string
}
