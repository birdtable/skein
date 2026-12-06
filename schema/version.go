package schema

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Version is the public schema's version (13.5): the record schema, the
// configuration tables and the four APIs are one schema, and v1 freezes them
// together, so every generated artifact names this one constant and a client
// asks one question, which version. schema/gen turns it into each artifact's
// stamp; its TestVersionAgrees reads every stamp back and requires this.
const Version = "1.0.0"

// Version's numbers, for Current; a release changes all four constants.
const (
	major = 1
	minor = 0
	patch = 0
)

// A Semver is a version's three numbers: a major for a change a reader
// can't ignore, a minor for an addition, a patch for neither.
type Semver struct{ Major, Minor, Patch int }

// String is v as major.minor.patch.
func (v Semver) String() string { return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch) }

// errForm is a version not written major.minor.patch.
var errForm = errors.New("a version is three numbers, major.minor.patch, with no leading zero")

// Parse reads s as major.minor.patch: three numbers, none negative, none
// with a leading zero, and nothing before or after them.
func Parse(s string) (Semver, error) {
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return Semver{}, fmt.Errorf("%q: %w", s, errForm)
	}
	var n [3]int
	for i, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil || v < 0 || p != strconv.Itoa(v) {
			return Semver{}, fmt.Errorf("%q: %w", s, errForm)
		}
		n[i] = v
	}
	return Semver{Major: n[0], Minor: n[1], Patch: n[2]}, nil
}

// Current is Version as its three numbers. They are constants beside it,
// and TestVersionIsOneZeroZero holds Version to read as them.
func Current() Semver { return Semver{Major: major, Minor: minor, Patch: patch} }
