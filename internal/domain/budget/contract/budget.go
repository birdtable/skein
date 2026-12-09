package contract

// A budget's verdict (D12, ruling 6): what other packages take from
// domain/budget's Verdict, the warnings status and the report print and the
// lead's notice. A budget warns and never stops: stopping is a person's call.

// A Budget is one budget key: Limit in its unit, 0 for unset, and WarnAt,
// the percent of it from which it warns, 0 for domain/budget's WarnAt.
type Budget struct {
	Limit  int64
	WarnAt int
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

// The verdicts. OK is under the warning or unset; Warning is from WarnAt
// percent (the lead is told once, #346); Past is the budget spent, which
// warns and stops nothing; Unread is a spend that could not be read, never
// taken as 0.
const (
	OK      Verdict = "ok"
	Warning Verdict = "warn"
	Past    Verdict = "past"
	Unread  Verdict = "unread"
)

// A Decision is a Verdict with the reason a person reads.
type Decision struct {
	Verdict Verdict
	Reason  string
}
