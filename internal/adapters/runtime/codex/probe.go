package codex

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// A Pin is the range of codex versions a machine takes, both ends included:
// the machine's [runtimes.codex] pin. An empty end is open, so
// the zero Pin takes any version. A caller hands it in.
type Pin struct {
	Min, Max string
}

func (p Pin) String() string {
	switch {
	case p.Min == "" && p.Max == "":
		return "any version"
	case p.Max == "":
		return p.Min + " or later"
	case p.Min == "":
		return p.Max + " or earlier"
	}
	return p.Min + " to " + p.Max
}

// The ways a probe refuses.
var (
	ErrOutsidePin = errors.New("codex's version is outside the machine's pin")
	ErrVersion    = errors.New("codex's version could not be read")
)

// Probe reads the version of the codex in home ("" for the default one)
// and refuses one outside pin, naming the pin. Whether codex is logged in
// is the account adapter's to say, not the runtime's (ruling 48), so Probe
// reports the version alone.
func Probe(ctx context.Context, home string, pin Pin) (string, error) {
	lo, err := bound(pin.Min)
	if err != nil {
		return "", fmt.Errorf("the pin's lower end: %w", err)
	}
	hi, err := bound(pin.Max)
	if err != nil {
		return "", fmt.Errorf("the pin's upper end: %w", err)
	}
	out, err := Exec(ctx, Call{Args: []string{"--version"}, Home: home})
	if err != nil {
		return "", err
	}
	// codex prints "codex-cli 0.46.0": the version is the last word
	words := strings.Fields(string(out))
	if len(words) == 0 {
		return "", fmt.Errorf("%w: codex --version printed nothing", ErrVersion)
	}
	v := words[len(words)-1]
	n, err := numbers(v)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrVersion, err)
	}
	if lo != nil && compare(n, lo) < 0 || hi != nil && compare(n, hi) > 0 {
		return v, fmt.Errorf("%w: codex %s, and the pin is %s ([runtimes.codex] in machine.toml)", ErrOutsidePin, v, pin)
	}
	return v, nil
}

// bound is a pin's end as numbers, nil for an open one.
func bound(s string) ([]int, error) {
	if s == "" {
		return nil, nil
	}
	return numbers(s)
}

// numbers is a dotted version, 0.46.0, as its numbers. Anything else, a
// pre-release suffix among it, is refused rather than read as a guess.
func numbers(v string) ([]int, error) {
	parts := strings.Split(v, ".")
	n := make([]int, len(parts))
	for i, p := range parts {
		x, err := strconv.Atoi(p)
		if err != nil || x < 0 || p != strconv.Itoa(x) {
			return nil, fmt.Errorf("%q is not a dotted version of numbers, as 0.46.0", v)
		}
		n[i] = x
	}
	return n, nil
}

// compare orders two versions number by number, a missing number as 0, so
// 0.46 and 0.46.0 are one version.
func compare(a, b []int) int {
	for i := range max(len(a), len(b)) {
		var x, y int
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}
