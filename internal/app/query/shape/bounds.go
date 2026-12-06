package api //nolint:revive,nolintlint // the contract's package, named before this file; revive names it on one file of the package, and which one moves with GOOS

// The bounds of the contract: what one answer of each route covers at most.
// A request past a route's window cap or its page limit is refused with 400
// and an Error whose Code says which, never answered with less than it
// asked for.

// The codes an Error carries when a request is past a route's bounds.
const (
	CodeWindowCap = "window-cap" // the window from= to= is longer than the route answers
	CodePageLimit = "page-limit" // the answer would hold more items than one answer holds
)

// MinWindowDays is the window cap where the runtime keeps its transcripts for less:
// a window reaches back as far as a transcript can still hold
// (cleanupPeriodDays), and never less than this.
const MinWindowDays = 30

// MaxBuckets is the most buckets one history answer holds: a month by the
// hour is 720, by the minute a day and a bit.
const MaxBuckets = 2000

// Bound is one route's bounds, as a reader of the contract is told them.
type Bound struct {
	Route string
	// Window is the longest window the route answers, in words; "" when it
	// takes no window.
	Window string
	// Page is the most items one answer holds, in words; "" when it takes
	// no page.
	Page string
	// None is why the route takes neither, when it takes neither.
	None string
}

// Bounds is every route's bounds, in the order of the routes.
func Bounds() []Bound {
	const (
		window    = "30 days, or as long as the runtime keeps its transcripts where that is longer"
		notServed = "not served: it answers 404"
	)
	return []Bound{
		{Route: RouteHealth, None: "the server's name, version and schema: one fixed answer"},
		{Route: RouteProjects, None: "the machine now, one row per known project"},
		{Route: RouteRegistry, None: "the registry's projects, read from its one file"},
		{Route: RouteSnapshot, None: "one moment; its feed is the 24 hours before it, at most 50 events, which the server holds"},
		{Route: RouteAgent, Window: window},
		{Route: RouteHistory, Window: window, Page: "2000 buckets"},
		{Route: RouteRelations, Window: window},
		{Route: RouteActivity, None: notServed},
		{Route: RouteTimeline, None: notServed},
		{Route: RouteSamples, None: notServed},
		{Route: RouteCapacity, None: "one profile of machine.toml"},
		{Route: RouteEvents, None: "a stream of what changed, one event at a time"},
	}
}
