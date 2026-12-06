// Package shard is TestShard's fixture: a package whose TestMain shards, as internal/cli/cmd's
// does. Each test prints the pid it ran in; TestRed is red when SHARD_FIXTURE_RED is set.
package shard

import (
	"context"
	"flag"
	"os"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

func TestMain(m *testing.M) {
	code, err := testkit.Main(tests(func() int {
		flag.Parse() // Shard reads the run's flags, and m.Run parses them once
		if code, parent := clitest.Shard(context.Background(), false); parent {
			return code
		}
		return m.Run()
	}), testkit.Keep(clitest.ShardVars()...), testkit.Keep("SHARD_FIXTURE_RED"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// tests is the shard and then the tests, run inside Main's isolation as m.Run is.
type tests func() int

// Run runs them.
func (f tests) Run() int { return f() }

func ran(t *testing.T) { t.Logf("pid %d", os.Getpid()) }

func TestOne(t *testing.T)   { ran(t) }
func TestTwo(t *testing.T)   { ran(t) }
func TestThree(t *testing.T) { ran(t) }
func TestFour(t *testing.T)  { ran(t) }
func TestFive(t *testing.T)  { ran(t) }
func TestSix(t *testing.T)   { ran(t) }

func TestSub(t *testing.T) {
	t.Run("a", ran)
	t.Run("b", ran)
}

func TestRed(t *testing.T) {
	ran(t)
	if os.Getenv("SHARD_FIXTURE_RED") != "" {
		t.Fatal("red, as asked")
	}
}
