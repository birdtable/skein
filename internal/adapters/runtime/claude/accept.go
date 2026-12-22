package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/birdtable/go-files/nowait"

	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// AcceptKey is the .claude.json key Claude reads for the acceptance of
// bypassPermissions' disclaimer, and AcceptSetting the settings.json key it
// moves it to.
const (
	AcceptKey     = "bypassPermissionsModeAccepted"
	AcceptSetting = "skipDangerousModePermissionPrompt"
)

// AcceptTested are the Claude Code versions in whose binary AcceptKey was
// read as the key Claude honors. Accept writes for no other version: on one
// outside it the key may have moved again, and a write that does nothing is
// worse than none.
var AcceptTested = []string{"2.1.312"}

// UntestedVersionError is a Claude whose acceptance key skein has not read.
type UntestedVersionError struct{ Version string }

func (e *UntestedVersionError) Error() string {
	return fmt.Sprintf("Claude %s is not a version whose acceptance key skein has read, so it is not recorded", e.Version)
}

// Unwrap makes it a spec.ErrNotRecorded.
func (e *UntestedVersionError) Unwrap() error { return spec.ErrNotRecorded }

// NotRecordedError is an acceptance skein did not record because it could not
// read what it needs to: the home, or Claude's version. It is never a reason
// to write, and never a silence.
type NotRecordedError struct{ Why string }

func (e *NotRecordedError) Error() string { return e.Why + ", so it is not recorded" }

// Unwrap makes it a spec.ErrNotRecorded.
func (e *NotRecordedError) Unwrap() error { return spec.ErrNotRecorded }

// Accepted is whether h has accepted mode's disclaimer: Yes where mode asks
// for none, or where the home's settings.json sets AcceptSetting or
// .claude.json still holds AcceptKey. A home Claude has started once since
// it moved the key has the setting and no key, so both are read. No is only
// where both were read and neither says it; a file that cannot be read is
// unread, never accepted and never not.
func Accepted(h Home, mode string) (spec.Tri, error) {
	if mode != Bypass {
		return spec.Yes, nil
	}
	var unread error
	switch s, err := ReadSettings(h.Dir); {
	case err == nil && s.SkipDangerousPrompt != nil && *s.SkipDangerousPrompt:
		return spec.Yes, nil
	case err != nil && !errors.Is(err, ErrNoSettings):
		unread = err
	}
	path, err := GlobalFile(h)
	if err != nil {
		return spec.Unread, err
	}
	b, err := readNoWait(path, MaxGlobal)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if unread != nil {
			return spec.Unread, unread
		}
		return spec.No, nil
	case errors.Is(err, nowait.ErrOverCap):
		return spec.Unread, fmt.Errorf("%s holds more than the %d bytes this reader takes", path, MaxGlobal)
	case err != nil:
		return spec.Unread, err
	}
	t, err := ParseAccepted(b)
	if t == spec.No && unread != nil {
		return spec.Unread, unread
	}
	return t, err
}

// ParseAccepted is whether a .claude.json's bytes hold AcceptKey as true.
func ParseAccepted(b []byte) (spec.Tri, error) {
	var g struct {
		Accepted *bool `json:"bypassPermissionsModeAccepted"`
	}
	if err := json.Unmarshal(b, &g); err != nil {
		return spec.Unread, errors.New("it is not the JSON Claude writes: " + err.Error())
	}
	if g.Accepted != nil && *g.Accepted {
		return spec.Yes, nil
	}
	return spec.No, nil
}

// Accept records the acceptance in h: AcceptKey set to true in h's
// .claude.json, by the replacement Trust makes, and nothing else changed.
func Accept(h Home) error {
	return replaceGlobal(h, "recorded the "+Bypass+" acceptance", withAccepted)
}

// withAccepted is b, a .claude.json (nil is none yet), with AcceptKey true,
// and whether that changed it. Every other key is kept as written.
func withAccepted(b []byte) (out []byte, changed bool, err error) {
	top, err := globalObject(b)
	if err != nil {
		return nil, false, err
	}
	if t, _ := ParseAccepted(b); t == spec.Yes && len(b) > 0 {
		return b, false, nil
	}
	top[AcceptKey] = json.RawMessage("true")
	out, err = json.MarshalIndent(top, "", "  ")
	return append(out, '\n'), true, err
}

// acceptDecision is what Accept would do for the home labelled label: write is
// the home to write to, or nil where there is nothing to do. A home or a
// version that cannot be read, and a Claude whose key skein has not read, are
// errors that say the acceptance is not recorded. Accept and Unaccepted both
// read it, so the plan and the apply cannot disagree.
func (c *Claude) acceptDecision(ctx context.Context, label, mode string) (write *Home, err error) {
	if mode != Bypass {
		return nil, nil
	}
	for _, h := range c.Homes {
		if h.Label != label {
			continue
		}
		t, err := Accepted(h, mode)
		if err != nil {
			return nil, &NotRecordedError{Why: "the home could not be read: " + redact.Pathless(err)}
		}
		if t != spec.No {
			return nil, nil
		}
		info, err := c.Detect(ctx)
		if err != nil {
			return nil, &NotRecordedError{Why: "Claude's version could not be read: " + err.Error()}
		}
		if !slices.Contains(AcceptTested, info.Version) {
			return nil, &UntestedVersionError{Version: info.Version}
		}
		return &h, nil
	}
	return nil, nil
}

// Accept is Accept for the home labelled label, when mode asks for the
// acceptance, every home read says nobody has made it, and this Claude is one
// whose key was read. It says what it recorded, "" when there was nothing to
// do; a home or a version it could not read, or a Claude outside AcceptTested,
// is an error that wraps spec.ErrNotRecorded and nothing is written. It is
// spec.Accepter, and an act of ctx's step.
func (c *Claude) Accept(ctx context.Context, label, mode string) (recorded string, err error) {
	err = step.Act(ctx, func(ctx context.Context) error {
		recorded, err = c.accept(ctx, label, mode)
		return err
	})
	return recorded, err
}

func (c *Claude) accept(ctx context.Context, label, mode string) (string, error) {
	h, err := c.acceptDecision(ctx, label, mode)
	if err != nil || h == nil {
		return "", err
	}
	if err := Accept(*h); err != nil {
		return "", err
	}
	return mode + " in " + label, nil
}

// Unaccepted is, where the home labelled label has not accepted mode's
// disclaimer, what --apply does about it, ready to follow a sentence: ""
// where nothing is missing. Where Accept would not record it, it says why, in
// the words Accept's error carries. It is spec.Accepter.
func (c *Claude) Unaccepted(ctx context.Context, label, mode string) string {
	h, err := c.acceptDecision(ctx, label, mode)
	var untested *UntestedVersionError
	var notRecorded *NotRecordedError
	switch {
	case errors.As(err, &untested):
		return fmt.Sprintf(": --apply does not record it, since Claude %s is not a version whose acceptance key skein has read (%s)", untested.Version, strings.Join(AcceptTested, ", "))
	case errors.As(err, &notRecorded):
		return ": --apply does not record it, since " + notRecorded.Why
	case h != nil:
		if why := WriteRefusal(*h); why != "" {
			return ": --apply refuses this start, since " + why
		}
		return ": --apply records it first (once per home)"
	}
	return ""
}

// UnacceptedNote is Unaccepted over homes, for a caller that holds no Claude.
func UnacceptedNote(ctx context.Context, homes []Home, label, mode string) string {
	return (&Claude{Homes: homes}).Unaccepted(ctx, label, mode)
}
