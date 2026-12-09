package formation

import (
	"net/url"
	"path/filepath"
	"time"
)

// An Anchoring is [record] anchor = { to = "...", every = "1h" }.
type Anchoring struct {
	// To is a time stamp service's http or https address, or the full path
	// of a folder each receipt is written to once.
	To string `toml:"to" json:"to"`
	// Every is how long between sends, "" for DefaultAnchorEvery.
	Every string `toml:"every" json:"every,omitempty"`
}

// The anchor_kind of each thing To may name.
const (
	AnchorService = "tsa"
	AnchorFolder  = "file"
)

// DefaultAnchorEvery is every unset.
const DefaultAnchorEvery = time.Hour

// Kind is which anchor To names, "" where it names neither. An address that
// holds a user, a password, a query or a fragment names neither: skein
// holds no credential.
func (a Anchoring) Kind() string {
	if filepath.IsAbs(a.To) {
		return AnchorFolder
	}
	u, err := url.Parse(a.To)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	return AnchorService
}

// Interval is how long between sends.
func (a Anchoring) Interval() time.Duration {
	if d, ok := ParseDuration(a.Every); ok {
		return d
	}
	return DefaultAnchorEvery
}

// An AnchorSetting is an anchor as a round runs it, the shape of
// anchoring.Setting, which converts it: no Kind where there is no anchor or
// To names nothing skein sends to.
type AnchorSetting struct {
	Kind, To string
	Every    time.Duration
}

// Setting is a's AnchorSetting, the zero one where a is nil.
func (a *Anchoring) Setting() AnchorSetting {
	if a == nil {
		return AnchorSetting{}
	}
	return AnchorSetting{Kind: a.Kind(), To: a.To, Every: a.Interval()}
}

// Anchoring is the roster's [record] anchor, nil where it names none.
func (f *Formation) Anchoring() *Anchoring {
	if f.Record == nil {
		return nil
	}
	return f.Record.Anchor
}

// checkAnchor refuses a [record] anchor that would send nowhere.
func (f *Formation) checkAnchor(bad func(string, string, ...any)) {
	a := f.Anchoring()
	if a == nil {
		return
	}
	if a.Kind() == "" {
		bad("record.anchor", "anchor to is a time stamp service's http or https address, with no user, password or query, or the full path of a folder")
	}
	if _, ok := ParseDuration(a.Every); a.Every != "" && !ok {
		bad("record.anchor", "anchor every %q is not a time like 30m or 2h", a.Every)
	}
}
