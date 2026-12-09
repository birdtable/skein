package clitest

// Shard runs a test package's tests in child processes of its own test binary, side by side
// (#3450). A package whose tests run the commands in process, as internal/cli/cmd's do, reads
// process env and package globals in nearly every test, so t.Parallel cannot run them together;
// a child process each can, since each has its own env and globals.

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"
)

// The variables the sharder sets for its children. A child's TestMain isolates first, as the
// parent's does, so a package that shards keeps them by name: ShardVars.
const (
	// ShardsVar sets the number of children at once; 1 runs every test in this process.
	ShardsVar = "CLITEST_SHARDS"
	// defaultShards is the number of children when ShardsVar is unset.
	defaultShards = 4
	// shardChildVar marks a child, which runs its tests and never shards again.
	shardChildVar = "CLITEST_SHARD_CHILD"
	// binaryVar is the path of the binary the parent built, for each child's Binary.
	binaryVar = "CLITEST_BINARY"
)

// ShardVars are the variables Shard hands its children and reads in them, for a sharding package's
// TestMain to keep through testkit.Main (testkit.Keep(clitest.ShardVars()...)).
func ShardVars() []string { return []string{ShardsVar, shardChildVar, binaryVar} }

// shardOff are the flags under which the run stays in this process: their output is one file
// the testing package writes once for the whole run, or the run is not a run of the tests.
func shardOff() []string {
	return []string{"test.list", "test.bench", "test.fuzz", "test.coverprofile", "test.cpuprofile",
		"test.memprofile", "test.blockprofile", "test.mutexprofile", "test.trace"}
}

// Shard is called by a test package's TestMain right after flag.Parse, inside testkit.Main, with the
// context the children run under. In a parent, it runs the
// package's tests in child processes and returns their result with parent true; TestMain then
// cleans up and exits with code, and runs nothing itself. In a child, with ShardsVar at 1, under
// a flag of shardOff, before the flags are parsed, or when the run holds one test or none, it
// returns parent false and
// TestMain goes on to m.Run as before. binary builds the binary under test once, in the parent,
// for a package whose tests call Binary; the children then use that one.
//
// Each child gets the caller's flags as they were, with -test.run replaced by its chunk's names,
// each anchored (a -run naming subtests, with a slash, runs in this process): -skip, -count,
// -timeout, -failfast, -shuffle and -v reach it unchanged, and
// race is the binary's own. A child's output is printed whole when it ends, so -v and -json
// read as one run; a red child fails the run and its chunk's names are printed after it.
func Shard(ctx context.Context, binary bool) (code int, parent bool) {
	if os.Getenv(shardChildVar) != "" || !flag.Parsed() {
		return 0, false
	}
	n := shardCount()
	if n <= 1 {
		return 0, false
	}
	for _, name := range shardOff() {
		if f := flag.Lookup(name); f != nil && f.Value.String() != "" && f.Value.String() != f.DefValue {
			return 0, false
		}
	}
	self, err := os.Executable()
	if err != nil {
		return 0, false
	}
	run := flagValue("test.run")
	if strings.Contains(run, "/") { // a run of named subtests is a focused run; go's own reading of it stands
		return 0, false
	}
	names, err := listTests(ctx, self, run)
	if err != nil {
		fmt.Fprintf(os.Stderr, "clitest: could not list the tests: %v\n", err)
		return 1, true
	}
	if len(names) <= 1 { // nothing to run side by side; a -run that matches nothing says so here
		return 0, false
	}
	env := append(testkit.Clean(os.Environ()), shardChildVar+"=1")
	if binary {
		p, err := named()
		if err != nil {
			fmt.Fprintf(os.Stderr, "clitest: could not build the binary under test:\n%v\n", err)
			return 1, true
		}
		env = append(env, binaryVar+"="+p)
	}
	return runChunks(ctx, self, childArgs(os.Args[1:]), env, chunks(names, n), flagValue("test.failfast") == "true"), true
}

// shardCount is ShardsVar where it is a number, else 4: internal/cli/cmd's measured times pack
// into four groups of about 14 s, and more would take more cores on every push (the hub's plan v3).
func shardCount() int {
	if v, err := strconv.Atoi(os.Getenv(ShardsVar)); err == nil {
		return v
	}
	return defaultShards
}

// childTimeout is how long go-proc lets a child run: the run's own -timeout and a minute more, so
// the child's own panic names the test that hung before its tree is ended; with no -timeout, a day.
func childTimeout() time.Duration {
	if d, err := time.ParseDuration(flagValue("test.timeout")); err == nil && d > 0 {
		return d + time.Minute
	}
	return 24 * time.Hour
}

// childOutput is the most each stream of a child may write: far past a package's -v output.
const childOutput = 1 << 28

// runChild runs this test binary through go-proc's proc.Run (A-14: no exec of its own, R8), its
// stdout and stderr into out in the order they were written, and none of it kept a second time in
// the run's result (Stream), and whether it exited 0.
func runChild(ctx context.Context, self string, args, env []string, out *bytes.Buffer) error {
	r, err := proc.Run(ctx, proc.Cmd{Path: self, Args: args, Env: env,
		Stdout: out, Stderr: out, Stream: true, Timeout: childTimeout(), MaxOutput: childOutput})
	if err == nil && r.Code != 0 {
		err = fmt.Errorf("exit status %d", r.Code)
	}
	return err
}

func flagValue(name string) string {
	if f := flag.Lookup(name); f != nil {
		return f.Value.String()
	}
	return ""
}

// listTests is the names of the tests, examples and fuzz targets a -run of top runs, in the
// package's order, read from a child's -test.list.
func listTests(ctx context.Context, self, top string) ([]string, error) {
	if top == "" {
		top = "."
	}
	var out bytes.Buffer
	if err := runChild(ctx, self, []string{"-test.list", top}, append(testkit.Clean(os.Environ()), shardChildVar+"=1"), &out); err != nil {
		return nil, fmt.Errorf("%w\n%s", err, out.Bytes())
	}
	var names []string
	for l := range strings.SplitSeq(out.String(), "\n") {
		for _, p := range []string{"Test", "Example", "Fuzz"} {
			if strings.HasPrefix(l, p) {
				names = append(names, l)
			}
		}
	}
	return names, nil
}

// childArgs is args without -test.run, which each chunk sets, and without -test.testlogfile,
// one file the testing package writes for this process alone: go test then caches no result.
func childArgs(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, _, hasValue := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if name == "test.run" || name == "run" || name == "test.testlogfile" {
			if !hasValue {
				i++
			}
			continue
		}
		out = append(out, a)
	}
	return out
}

// chunks splits names into about four chunks a child, in order, so a child that draws slow
// tests does not hold the run while the others wait.
func chunks(names []string, n int) [][]string {
	size := max(1, (len(names)+4*n-1)/(4*n))
	var out [][]string
	for len(names) > 0 {
		k := min(size, len(names))
		out = append(out, names[:k])
		names = names[k:]
	}
	return out
}

// runPattern anchors each of names.
func runPattern(names []string) string {
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = regexp.QuoteMeta(n)
	}
	return "^(" + strings.Join(quoted, "|") + ")$"
}

// runChunks runs each chunk in a child, n at a time, and prints each child's output whole as it
// ends. It is 0 only when every child ended 0 and every line reached stdout; with failfast no
// chunk starts after a red one.
func runChunks(ctx context.Context, self string, args, env []string, all [][]string, failfast bool) int {
	n := min(shardCount(), len(all))
	work := make(chan []string)
	var (
		mu  sync.Mutex
		red bool
		wg  sync.WaitGroup
	)
	for range n {
		wg.Go(func() {
			for names := range work {
				var out bytes.Buffer
				err := runChild(ctx, self, slices.Concat(args, []string{"-test.run=" + runPattern(names)}), env, &out)
				mu.Lock()
				if !printChild(out.Bytes(), names, err) {
					red = true
				}
				mu.Unlock()
			}
		})
	}
	for _, names := range all {
		mu.Lock()
		stop := failfast && red
		mu.Unlock()
		if stop {
			break
		}
		work <- names
	}
	close(work)
	wg.Wait()
	verdict := "PASS"
	if red {
		verdict = "FAIL"
	}
	if _, err := fmt.Fprintln(os.Stdout, verdict); err != nil || red {
		return 1
	}
	return 0
}

// printChild prints a child's output whole on stdout, and after a red child the tests its chunk
// held. It is true when the child ended 0 and every line landed: output go test never read is
// not a pass.
func printChild(out []byte, names []string, err error) bool {
	b := trimVerdict(out)
	if err != nil {
		b = fmt.Appendf(b, "clitest: a child ended red (%v); its tests: %s\n", err, strings.Join(names, " "))
	}
	_, werr := os.Stdout.Write(b)
	return err == nil && werr == nil
}

// trimVerdict is a child's output without its closing PASS or FAIL line: the parent prints one
// for the whole run, so the run reads as one to go test and test2json.
func trimVerdict(out []byte) []byte {
	s := strings.TrimRight(string(out), "\n")
	if s == "" {
		return nil
	}
	i := strings.LastIndexByte(s, '\n')
	if last := s[i+1:]; last == "PASS" || last == "FAIL" {
		s = s[:i+1]
	} else {
		s += "\n"
	}
	return []byte(s)
}
