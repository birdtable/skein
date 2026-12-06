package proc

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Footprint is pid's PSS, from /proc/<pid>/smaps_rollup: the tree's fair
// share of shared pages, which is the number Linux sums (D20).
func Footprint(pid int) (int64, error) {
	return pss(filepath.Join("/proc", strconv.Itoa(pid), "smaps_rollup"))
}

func pss(path string) (int64, error) {
	f, err := os.Open(path) //nolint:gosec // /proc/<pid>/smaps_rollup
	if err != nil {
		return 0, err
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "Pss:"); ok {
			kb, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimSpace(v), " kB"), 10, 64)
			if err != nil {
				return 0, err
			}
			return kb << 10, nil
		}
	}
	return 0, errors.New("no Pss line in " + path)
}
