// Package rangekey holds a roster's skein key to the running skein. skein.toml's `skein =
// ">=0.4"` names the releases the project was written for, and a skein outside them would run
// it with keys it ignores or reads otherwise. check and plan ask it; it reads nothing.
//
// A range is one or more constraints, separated by commas or spaces, each an operator (>=, >,
// <=, <, =) and a version, MAJOR.MINOR or MAJOR.MINOR.PATCH, with or without a leading v. A
// bare version is the least release, ">=" it: every roster written before ranges, `skein =
// "0.1"`, keeps the meaning it had.
package rangekey

import (
	"fmt"
	"strconv"
	"strings"
)

// An Outcome is what a range says of the running skein.
type Outcome int

const (
	// Absent is no range: nothing to hold the running skein to, and it passes.
	Absent Outcome = iota
	// Holds is a range the running skein is inside.
	Holds
	// Refused is a range the running skein is outside: check and plan refuse the roster.
	Refused
	// Unparsable is a range that reads as no range: a finding, which names what to write.
	Unparsable
	// Unread is a running skein with no release number, a build no tag reaches
	// (v0.0.0-<commit>): the range is not compared, and the finding says so (R5).
	Unread
)

// A Finding is what Check says of one range at one running skein.
type Finding struct {
	Outcome Outcome
	Range   string // as skein.toml writes it
	Running string // as the binary is stamped
	// Text is the line check and plan print, "" for Absent and Holds.
	Text string
}

// Refuses is whether the roster is refused: only a range the running skein is outside.
func (f Finding) Refuses() bool { return f.Outcome == Refused }

// Check holds the running skein, as the binary is stamped ("v0.14.2"), to rng, as skein.toml
// writes it.
func Check(rng, running string) Finding {
	f := Finding{Range: rng, Running: running}
	if strings.TrimSpace(rng) == "" {
		f.Outcome = Absent
		return f
	}
	cs, err := parseRange(rng)
	if err != nil {
		f.Outcome = Unparsable
		f.Text = fmt.Sprintf("skein = %q in skein.toml is no version range (%v): write a version, \"0.14\", or a range, \">=0.14, <1.0\"", rng, err)
		return f
	}
	v, ok := release(running)
	if !ok {
		f.Outcome = Unread
		f.Text = fmt.Sprintf("this skein, %s, has no release number, so skein.toml's range %q is not compared", orUnread(running), rng)
		return f
	}
	for _, c := range cs {
		if !c.holds(v) {
			f.Outcome = Refused
			f.Text = fmt.Sprintf("skein.toml asks for skein %q, and this is skein %s: run a skein inside the range, or change the range", rng, running)
			return f
		}
	}
	f.Outcome = Holds
	return f
}

// A version is a release number; a constraint's patch is 0 where it names none.
type version struct{ major, minor, patch int }

func (v version) compare(w version) int {
	switch {
	case v.major != w.major:
		return cmpInt(v.major, w.major)
	case v.minor != w.minor:
		return cmpInt(v.minor, w.minor)
	}
	return cmpInt(v.patch, w.patch)
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// A constraint is one operator and its version.
type constraint struct {
	op string
	v  version
}

func (c constraint) holds(v version) bool {
	d := v.compare(c.v)
	switch c.op {
	case ">=":
		return d >= 0
	case ">":
		return d > 0
	case "<=":
		return d <= 0
	case "<":
		return d < 0
	}
	return d == 0 // "="
}

// ops are the operators, the two-character ones first so ">=" never reads as ">".
func ops() []string { return []string{">=", "<=", ">", "<", "="} }

// parseRange reads a range: constraints separated by commas or spaces, an operator glued to
// its version or a space apart.
func parseRange(rng string) ([]constraint, error) {
	fields := strings.Fields(strings.ReplaceAll(rng, ",", " "))
	var cs []constraint
	for i := 0; i < len(fields); i++ {
		tok, op := fields[i], ">="
		for _, o := range ops() {
			if rest, ok := strings.CutPrefix(tok, o); ok {
				op, tok = o, rest
				if tok == "" && i+1 < len(fields) {
					i++
					tok = fields[i]
				}
				break
			}
		}
		v, err := parseVersion(tok)
		if err != nil {
			return nil, err
		}
		cs = append(cs, constraint{op, v})
	}
	if len(cs) == 0 {
		return nil, fmt.Errorf("no version in it")
	}
	return cs, nil
}

// parseVersion reads MAJOR.MINOR or MAJOR.MINOR.PATCH, with or without a leading v.
func parseVersion(s string) (version, error) {
	parts := strings.Split(strings.TrimPrefix(s, "v"), ".")
	if len(parts) < 2 || len(parts) > 3 {
		return version{}, fmt.Errorf("%q is no version: MAJOR.MINOR or MAJOR.MINOR.PATCH", s)
	}
	n := [3]int{}
	for i, p := range parts {
		x, err := strconv.Atoi(p)
		if err != nil || x < 0 || p == "" || (len(p) > 1 && p[0] == '+') {
			return version{}, fmt.Errorf("%q is no version: MAJOR.MINOR or MAJOR.MINOR.PATCH", s)
		}
		n[i] = x
	}
	return version{n[0], n[1], n[2]}, nil
}

// release is the running skein's release number: a tag's, "v0.14.2", or a test tag's,
// "v0.14.2-ci-test", whose suffix decides nothing here. A build no tag reaches, v0.0.0-<commit>,
// and an empty stamp have none.
func release(running string) (version, bool) {
	s, _, _ := strings.Cut(running, "-")
	v, err := parseVersion(s)
	if err != nil || strings.Count(strings.TrimPrefix(s, "v"), ".") != 2 || v == (version{}) {
		return version{}, false
	}
	return v, true
}

func orUnread(s string) string {
	if s == "" {
		return "unread"
	}
	return s
}
