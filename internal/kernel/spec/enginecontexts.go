package spec

import (
	"context"
	"time"
)

// The read of each agent's context from its transcripts, which skein-engine
// answers: a CLI asks, and reads no transcript of its own.

// EngineContextsPath is the read's path.
const EngineContextsPath = "/contexts"

// ContextsAsk asks for the context of each of Agents at At, from the
// transcripts under the config homes Homes.
type ContextsAsk struct {
	Contract int          `json:"contract"`
	Project  string       `json:"project"`
	At       time.Time    `json:"at"`
	Homes    []string     `json:"homes"`
	Agents   []ContextAsk `json:"agents"`
}

// A ContextAsk is one agent's part: the folder it works in, its session
// and binding, the sessions other agents of the roster hold (whose
// transcripts are never its), and its warning at Share percent of a Limit of
// tokens, its rise read over Window. A Window of 0 reads no rise. Mode asks
// for the permission mode its session was last seen in, and LastText for
// the last text of its binding's transcript.
type ContextAsk struct {
	Agent    string        `json:"agent"`
	Dir      string        `json:"dir"`
	Session  string        `json:"session,omitempty"`
	Binding  *Binding      `json:"binding,omitempty"`
	Others   []string      `json:"others,omitempty"`
	Limit    int           `json:"limit,omitempty"`
	Share    int           `json:"share,omitempty"`
	Window   time.Duration `json:"window,omitempty"`
	Mode     bool          `json:"mode,omitempty"`
	LastText bool          `json:"lastText,omitempty"`
}

// A ContextReading is an agent's context: Context nil where no transcript
// holds a reply, which is unread, never 0, and Unread then says why. Rise
// is nil where it neither reads a rate nor stands past its share. Mode and
// LastText answer the ask's: each "" where it was not asked or not read,
// and ModeUnread or LastUnread then says why, never a guess.
type ContextReading struct {
	Agent      string       `json:"agent"`
	Context    *int         `json:"context"`
	Unread     string       `json:"unread,omitempty"`
	Rise       *ContextRise `json:"rise,omitempty"`
	Mode       string       `json:"mode,omitempty"`
	ModeUnread string       `json:"modeUnread,omitempty"`
	LastText   string       `json:"lastText,omitempty"`
	LastUnread string       `json:"lastUnread,omitempty"`
}

// A ContextRise is how an agent's context rose over a window: PerMinute
// tokens a minute between the oldest and newest replies in it since the
// last compaction, and Read false where fewer than two replies say, which
// is unread, never 0. Since is when its warning began, zero where it has
// not: when its climb reached Share percent of its limit, or, from half its
// limit up, came within ContextWarnLead of it at the rate it rose then,
// whichever came first.
type ContextRise struct {
	PerMinute int       `json:"perMinute"`
	Read      bool      `json:"read"`
	Since     time.Time `json:"pastWarnSince,omitzero"`
	Share     int       `json:"warnShare"`
	// Unread says a transcript's replies did not read and no warning was
	// found: Since's zero then says nothing of the climb.
	Unread bool `json:"unread,omitempty"`
}

// ContextWarnLead is how near its limit, in minutes at the rate it rises,
// an agent's context is warned of before its share: a seat burning fast is
// told while it has the time to hand its work on.
const ContextWarnLead = 30 * time.Minute

// ContextWarnSpan is the least stretch of replies a rate is read over for
// that warning: a climb over less is a burst, and warns of nothing.
const ContextWarnSpan = 10 * time.Minute

// PastSince is when r's warning began: zero for a nil r or one not
// warned.
func (r *ContextRise) PastSince() time.Time {
	if r == nil {
		return time.Time{}
	}
	return r.Since
}

// PastShare is whether used tokens of limit stand at r's share or past
// it, false for a nil r, used unread or no limit: the warning a share
// began, where the lead did not.
func (r *ContextRise) PastShare(used *int, limit int) bool {
	return r != nil && used != nil && limit > 0 && int64(*used)*100 >= int64(limit)*int64(r.Share)
}

// WarnShare is the share r's warning is at, 0 for a nil r.
func (r *ContextRise) WarnShare() int {
	if r == nil {
		return 0
	}
	return r.Share
}

// EngineContextRows answers it, an agent's reading each.
type EngineContextRows struct {
	Contract int              `json:"contract"`
	Contexts []ContextReading `json:"contexts"`
}

// EngineContexts is the read through skein-engine's socket.
type EngineContexts interface {
	Contexts(ctx context.Context, q ContextsAsk) ([]ContextReading, error)
}
