package cmd

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/kernel/access"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// reached is a machine whose git login reaches every repo: the tests of
// everything but the logins.
func reached(_ context.Context, repo, _ string) access.Access {
	return access.Access{Check: access.Git, Of: repo, Got: spec.Yes}
}

// signedInTo is a machine whose every config home Claude is signed in to.
func signedInTo(label, _ string, _ bool) access.Access {
	return access.Access{Check: claude.Check, Of: "home " + label, Got: spec.Yes}
}

// The acceptance for a missing login: a fresh machine
// whose git login does not reach the roster's repo. doctor prints one
// finding, the plan prints that same text once and points every start it
// blocks to it (#2489), and up ends not ready having cloned and started nothing. The token git's
// words carried reaches neither (R6). The control: the login reaches it,
// doctor finds nothing and the plan blocks nothing.
//
// What it costs when this fails: a hundred agents each wait at a clone that
// cannot be made, or doctor and the plan say two different things about one
// missing login and the operator fixes the wrong one.
func TestAMissingGitLoginIsOneFindingThatDoctorAndThePlanShare(t *testing.T) {
	p := newProject(t, threeBuilders)
	o := p.origin(t)
	token := "ghp_" + strings.Repeat("a1B2", 9)
	asked := 0
	swap(t, &readAccess, func(_ context.Context, repo, u string) access.Access {
		asked++
		if u != "https://github.com/me/acme" {
			t.Errorf("read %s at %s", repo, u)
		}
		return access.Access{Check: access.Git, Of: repo, Got: spec.No, Detail: "ls-remote: Authentication failed for 'https://" + token + "@github.com/me/acme/'",
			Where: "the machine's git credential helper (osxkeychain) for github.com"}
	})

	r := ReadDoctor(context.Background(), time.Now, p.file)
	if r.Access.Repos != 1 || len(r.Access.Findings) != 1 {
		t.Fatalf("doctor's access: %+v", r.Access)
	}
	f := r.Access.Findings[0]
	want := "git: me/acme: no access (ls-remote: Authentication failed for 'https://[redacted: github-pat]@github.com/me/acme/'); where it's set: the machine's git credential helper (osxkeychain) for github.com"
	if f.Line != want || f.BlocksLine != "blocks: every agent of acme (3)" || f.Unread {
		t.Fatalf("the finding:\n%+v\nwant %s", f, want)
	}
	doc, code := capture(t, func() int { return Doctor(DoctorOptions{File: p.file}) })
	if code != ending.Code(ending.NotReady) {
		t.Errorf("doctor with a login missing exited %d, want %d as up does", code, ending.Code(ending.NotReady))
	}
	says(t, "doctor", doc, strings.TrimPrefix(want, "git: "), "; fix: "+f.Fix, "blocks: every agent of acme (3)")

	asked = 0
	dryRun(t, true)
	out, _ := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	says(t, "the dry run", out, "plan acme: 0 to start, 0 queued, 0 left as they are, 3 blocked", "builder-3           see git: me/acme", want)
	if strings.Count(out, want) != 1 || strings.Count(out, "see git: me/acme") != 3 || strings.Contains(out, "would clone") || asked != 1 {
		t.Errorf("the dry run printed the finding more than once, a clone, or read the login %d times:\n%s", asked, out)
	}

	con.SetDryRun(false)
	out, code = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != ending.Code(ending.NotReady) || len(o.argv) != 0 || len(p.starts()) != 0 {
		t.Fatalf("up exited %d, ran %v and started %v:\n%s", code, o.argv, p.starts(), out)
	}
	for _, said := range []string{doc, out} {
		if strings.Contains(said, token) {
			t.Fatalf("the login's token is printed:\n%s", said)
		}
	}

	swap(t, &readAccess, reached)
	r = ReadDoctor(context.Background(), time.Now, p.file)
	if len(r.Access.Findings) != 0 {
		t.Errorf("a reached repo is a finding: %+v", r.Access.Findings)
	}
	doc, code = capture(t, func() int { return Doctor(DoctorOptions{File: p.file}) })
	if code != 0 {
		t.Errorf("doctor with the login there exited %d:\n%s", code, doc)
	}
	says(t, "doctor, reached", doc, "1 of 1 roster repos reached")
	con.SetDryRun(true)
	out, _ = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if flat := strings.Join(strings.Fields(out), " "); strings.Contains(out, "blocked") || !strings.Contains(flat, "would clone me/acme") {
		t.Errorf("the plan with the login there:\n%s", out)
	}
}

// An access that could not be read blocks a start as a missing one does,
// says what could not be read, and makes doctor end not ready (R5, R9).
//
// What it costs when this fails: a login that could not be read passes as a
// login that is there, and a hundred starts wait at a clone that cannot be made.
func TestAnUnreadAccessBlocksAndDoctorSaysSo(t *testing.T) {
	p := newProject(t, threeBuilders)
	p.origin(t)
	swap(t, &readAccess, func(_ context.Context, repo, _ string) access.Access {
		return access.Access{Check: access.Git, Of: repo, Got: spec.Unread, Detail: "ls-remote did not answer within 15s", Where: "no git credential helper is set for github.com (git config credential.helper)"}
	})
	doc, code := capture(t, func() int { return Doctor(DoctorOptions{File: p.file}) })
	if code != ending.Code(ending.NotReady) {
		t.Errorf("doctor exited %d", code)
	}
	says(t, "doctor", doc, "me/acme: access not read (ls-remote did not answer within 15s)")
	dryRun(t, true)
	out, _ := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	says(t, "the dry run", out, "3 blocked", "git: me/acme: access not read (ls-remote did not answer within 15s)")
}

// A home the roster's agents start in that
// Claude is not signed in to is one finding, which doctor prints, naming
// the home by its label and whom it blocks, and the plan blocks each start
// there with, before it plans a folder for it; up ends not ready. The control: a
// signed-in home blocks nothing.
//
// What it costs when this fails: every agent of a home with no sign-in
// starts and waits at Claude's login, which is a person's, and nobody is
// told why.
func TestAHomeWithNoSignInIsOneFindingThatDoctorAndThePlanShare(t *testing.T) {
	p := newProject(t, threeBuilders)
	o := p.origin(t)
	swap(t, &ReadLogin, func(label, _ string, _ bool) access.Access {
		return access.Access{Check: claude.Check, Of: "home " + label, Got: spec.No, Detail: "its .claude.json names no signed-in account",
			Where: "home " + label + "'s own sign-in, which Claude writes to its .claude.json"}
	})
	want := "claude: home default: no access (its .claude.json names no signed-in account); where it's set: home default's own sign-in, which Claude writes to its .claude.json"

	r := ReadDoctor(context.Background(), time.Now, p.file)
	var got []string
	for _, f := range r.Access.Findings {
		got = append(got, f.Line+" | "+f.BlocksLine)
	}
	if len(got) != 1 || got[0] != want+" | blocks: every agent of acme (3)" {
		t.Fatalf("doctor's findings:\n%s", strings.Join(got, "\n"))
	}
	if _, code := capture(t, func() int { return Doctor(DoctorOptions{File: p.file}) }); code != ending.Code(ending.NotReady) {
		t.Errorf("doctor with a home signed out exited %d, want %d", code, ending.Code(ending.NotReady))
	}
	dryRun(t, true)
	out, _ := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	says(t, "the dry run", out, "3 blocked", "builder-3           see claude: home default", want)
	if strings.Count(out, want) != 1 || strings.Count(out, "see claude: home default") != 3 {
		t.Errorf("the dry run does not print the finding once and point 3 starts to it:\n%s", out)
	}
	if strings.Contains(out, "would clone") || strings.Contains(out, "would add") {
		t.Errorf("a blocked start's folder is planned:\n%s", out)
	}
	con.SetDryRun(false)
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != ending.Code(ending.NotReady) || len(o.argv) != 0 || len(p.starts()) != 0 {
		t.Fatalf("up exited %d, ran %v and started %v:\n%s", code, o.argv, p.starts(), out)
	}

	swap(t, &ReadLogin, signedInTo)
	if r := ReadDoctor(context.Background(), time.Now, p.file); len(r.Access.Findings) != 0 {
		t.Errorf("a signed-in home is a finding: %+v", r.Access.Findings)
	}
	if doc, code := capture(t, func() int { return Doctor(DoctorOptions{File: p.file}) }); code != 0 {
		t.Errorf("doctor with the home signed in exited %d:\n%s", code, doc)
	}
}
