package claude

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func accepted(t *testing.T, h Home, mode string) spec.Tri {
	t.Helper()
	got, err := Accepted(h, mode)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func claudeAt(version string, h Home) *Claude {
	return &Claude{Homes: []Home{h}, Git: gitread.DefaultBranch{}, Run: func(_ context.Context, _ Call) ([]byte, error) {
		return []byte(version + " (Claude Code)\n"), nil
	}}
}

// The acceptance is read from both places Claude reads it: the home's
// settings.json, where a Claude that has started once since it moved the key
// keeps it, and the legacy key in .claude.json. A mode that asks for no
// disclaimer needs none. Nothing read is not "accepted", and a file that
// cannot be read is unread, not "not accepted".
//
// What it costs when this fails: skein records an acceptance a home made
// already, or reads a home that never made it as done.
func TestTheAcceptanceIsReadFromTheSettingsAndTheLegacyKey(t *testing.T) {
	h, path := homeWith(t, "")
	if accepted(t, h, "default") != spec.Yes || accepted(t, h, "acceptEdits") != spec.Yes {
		t.Error("a mode with no disclaimer was read as unaccepted")
	}
	if accepted(t, h, Bypass) != spec.No {
		t.Error("a home with no files was read as accepted")
	}
	if err := os.WriteFile(path, []byte(`{"bypassPermissionsModeAccepted": true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if accepted(t, h, Bypass) != spec.Yes {
		t.Error("the legacy key was not read")
	}
	if err := os.WriteFile(path, []byte(`{"bypassPermissionsModeAccepted": false, "projects": {}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if accepted(t, h, Bypass) != spec.No {
		t.Error("a false key was read as accepted")
	}
	if err := os.WriteFile(filepath.Join(h.Dir, "settings.json"), []byte(`{"skipDangerousModePermissionPrompt": true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if accepted(t, h, Bypass) != spec.Yes {
		t.Error("the migrated setting was not read")
	}

	h, _ = homeWith(t, `not json`)
	if got, err := Accepted(h, Bypass); got != spec.Unread || err == nil {
		t.Errorf("an unreadable .claude.json: %v, %v", got, err)
	}
	h, _ = homeWith(t, `{}`)
	if err := os.WriteFile(filepath.Join(h.Dir, "settings.json"), []byte(`{"skipDangerousModePermissionPrompt": "yes"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := Accepted(h, Bypass); got != spec.Unread || err == nil {
		t.Errorf("an unreadable settings.json with nothing in .claude.json: %v, %v", got, err)
	}
}

// Claude.Accept writes for the home it is asked about, in bypass mode only,
// where nobody has accepted, and only on a version whose key was read; on
// another it writes nothing and says why. A home it does not hold, a mode
// that needs none and a home that has accepted are left alone.
//
// What it costs when this fails: skein writes a key a newer Claude no longer
// reads and the first pane still waits, with nothing said.
func TestClaudeAcceptNeedsTheModeTheHomeAndATestedVersion(t *testing.T) {
	ctx := context.Background()
	h, path := homeWith(t, `{"n":1}`)
	const before = `{"n":1}`

	c := claudeAt("2.1.312", h)
	for name, args := range map[string][2]string{"another mode": {"work", "acceptEdits"}, "no mode": {"work", ""}, "a home not held": {"other", Bypass}} {
		if got, err := c.Accept(ctx, args[0], args[1]); got != "" || err != nil {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	if b, _ := os.ReadFile(path); string(b) != before { //nolint:errcheck // the test's own file
		t.Fatalf("a call that had nothing to do wrote:\n%s", b)
	}

	untested := claudeAt("2.1.400", h)
	got, err := untested.Accept(ctx, "work", Bypass)
	var ue *UntestedVersionError
	if got != "" || !errors.As(err, &ue) || ue.Version != "2.1.400" || !errors.Is(err, spec.ErrNotRecorded) || !strings.Contains(err.Error(), "2.1.400") {
		t.Fatalf("an untested version: %q, %v", got, err)
	}
	if b, _ := os.ReadFile(path); string(b) != before { //nolint:errcheck // the test's own file
		t.Fatalf("an untested version wrote:\n%s", b)
	}

	if got, err := c.Accept(ctx, "work", Bypass); got != "bypassPermissions in work" || err != nil {
		t.Fatalf("a tested version: %q, %v", got, err)
	}
	if accepted(t, h, Bypass) != spec.Yes {
		t.Error("not accepted after")
	}
	b, _ := os.ReadFile(path) //nolint:errcheck // the test's own file
	if got, err := untested.Accept(ctx, "work", Bypass); got != "" || err != nil {
		t.Errorf("an accepted home on an untested version is nothing to do: %q, %v", got, err)
	}
	if again, _ := os.ReadFile(path); string(again) != string(b) { //nolint:errcheck // the test's own file
		t.Error("a second Accept rewrote the file")
	}
}

// The version is read whole: a suffix stays on it, so "2.1.312-rc.1" and
// "2.1.312.5" are not 2.1.312, fail the gate, and write nothing, while the
// plain one is still 2.1.312. The key was read in one build, and a build that
// is not exactly it is not vouched for.
//
// What it costs when this fails: a prerelease or a patched build is written
// to on the strength of another's binary (the gate fails open).
func TestASuffixedVersionIsNotTheVersionThatWasRead(t *testing.T) {
	ctx := context.Background()
	for out, want := range map[string]string{
		"2.1.312 (Claude Code)":          "2.1.312",
		"2.1.312-rc.1 (Claude Code)":     "2.1.312-rc.1",
		"2.1.312.5 (Claude Code)":        "2.1.312.5",
		"2.1.312+build.7 (Claude Code)":  "2.1.312+build.7",
		"Claude Code 2.1.312 (anything)": "2.1.312",
	} {
		h, path := homeWith(t, `{"n":1}`)
		c := claudeAt(strings.Fields(out)[0], h)
		c.Run = func(context.Context, Call) ([]byte, error) { return []byte(out + "\n"), nil }
		info, err := c.Detect(ctx)
		if err != nil || info.Version != want {
			t.Errorf("%q: version %q, %v, want %q", out, info.Version, err, want)
			continue
		}
		got, err := c.Accept(ctx, "work", Bypass)
		b, _ := os.ReadFile(path) //nolint:errcheck // the test's own file
		if want == "2.1.312" {
			if got == "" || err != nil || !strings.Contains(string(b), AcceptKey) {
				t.Errorf("%q: the version that was read: %q, %v\n%s", out, got, err, b)
			}
			continue
		}
		var ue *UntestedVersionError
		if got != "" || !errors.As(err, &ue) || ue.Version != want || strings.Contains(string(b), AcceptKey) || IsTested(want) {
			t.Errorf("%q: %q, %v, wrote:\n%s", out, got, err, b)
		}
	}
}

// The plan and the apply read one decision. Where Accept would not record
// the acceptance because it cannot read the home or Claude's version, or the
// version is not the one that was read, Unaccepted says so, in words that
// carry the reason and never promise a write; where it would record it, the
// plan says so and Accept does. Each of these is an error that wraps
// spec.ErrNotRecorded, so the start goes ahead and the ledger says it.
//
// What it costs when this fails: the plan says a start goes on and the apply
// refuses it, or the other way, over the same unreadable thing.
func TestThePlanAndTheApplyAgreeWhereTheAcceptanceCannotBeRecorded(t *testing.T) {
	ctx := context.Background()
	fresh := func(body string) Home { h, _ := homeWith(t, body); return h }
	failing := func(h Home, run Runner) *Claude { return &Claude{Homes: []Home{h}, Run: run} }
	cases := map[string]struct {
		mk      func() *Claude
		not     bool   // not recorded
		mention string // what the plan's words carry
	}{
		"a tested version":    {func() *Claude { return claudeAt("2.1.312", fresh(`{"n":1}`)) }, false, "records it first"},
		"an untested version": {func() *Claude { return claudeAt("2.1.400", fresh(`{"n":1}`)) }, true, "Claude 2.1.400 is not a version"},
		"a suffixed version":  {func() *Claude { return claudeAt("2.1.312-rc.1", fresh(`{"n":1}`)) }, true, "Claude 2.1.312-rc.1 is not a version"},
		"an unreadable version": {func() *Claude {
			return failing(fresh(`{"n":1}`), func(context.Context, Call) ([]byte, error) { return nil, errors.New("no claude") })
		}, true, "Claude's version could not be read"},
		"a version with no part": {func() *Claude {
			return failing(fresh(`{"n":1}`), func(context.Context, Call) ([]byte, error) { return []byte("nonsense"), nil })
		}, true, "Claude's version could not be read"},
		"an unreadable home": {func() *Claude { return claudeAt("2.1.312", fresh(`not json`)) }, true, "the home could not be read"},
	}
	for name, c := range cases {
		cl := c.mk()
		say := cl.Unaccepted(ctx, "work", Bypass)
		got, err := cl.Accept(ctx, "work", Bypass)
		if c.not {
			if !errors.Is(err, spec.ErrNotRecorded) || got != "" || !strings.Contains(say, "does not record it") || !strings.Contains(say, c.mention) || strings.Contains(say, "records it first") {
				t.Errorf("%s: plan %q, apply %q, %v", name, say, got, err)
			}
			continue
		}
		if err != nil || got == "" || !strings.Contains(say, c.mention) || strings.Contains(say, "does not record it") {
			t.Errorf("%s: plan %q, apply %q, %v", name, say, got, err)
		}
	}
	if say := claudeAt("2.1.400", fresh(`{"n":1}`)).Unaccepted(ctx, "work", "acceptEdits"); say != "" {
		t.Errorf("a mode with no disclaimer: %q", say)
	}
}

// The plan and the apply read one decision about a .claude.json they cannot
// write to. A file that holds null is no object to add a key to: the apply
// refuses the start by name and changes nothing, so the plan says it refuses,
// for the trust and for the acceptance, and never "trusts it first" or "records
// it first". A file they can write to keeps its promise.
//
// What it costs when this fails: the dry run promises a write the
// apply then refuses.
func TestThePlanAndTheApplyAgreeOnAGlobalFileHoldingNull(t *testing.T) {
	ctx := context.Background()
	const root = "/srv/acme"
	cases := map[string]struct {
		body    string
		refused bool
	}{
		"null":      {"null", true},
		"padded":    {"  null\n", true},
		"an object": {`{"n":1}`, false},
		"empty":     {"", false},
	}
	for name, c := range cases {
		h, path := homeWith(t, c.body)
		before, _ := os.ReadFile(path)
		cl := claudeAt("2.1.312", h)

		// The acceptance.
		say := cl.Unaccepted(ctx, "work", Bypass)
		got, err := cl.Accept(ctx, "work", Bypass)
		// The trust.
		why := cl.WriteRefusal("work")
		terr := Trust(h, root)

		if c.refused {
			if !strings.Contains(say, "this start is refused") || !strings.Contains(say, "holds null") || strings.Contains(say, "records it first") {
				t.Errorf("%s: the acceptance plan says %q", name, say)
			}
			if err == nil || got != "" || !strings.Contains(err.Error(), "holds null") {
				t.Errorf("%s: the acceptance apply: %q, %v", name, got, err)
			}
			if why == "" || terr == nil || !strings.Contains(why, "holds null") || !strings.Contains(terr.Error(), why) {
				t.Errorf("%s: the trust plan says %q, the apply %v", name, why, terr)
			}
			if after, _ := os.ReadFile(path); string(after) != string(before) {
				t.Errorf("%s: the file changed:\n%s", name, after)
			}
			continue
		}
		if !strings.Contains(say, "records it first") || err != nil || got == "" {
			t.Errorf("%s: the acceptance plan says %q, the apply %q, %v", name, say, got, err)
		}
		if why != "" || terr != nil {
			t.Errorf("%s: the trust plan says %q, the apply %v", name, why, terr)
		}
	}
}
