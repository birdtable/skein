//go:build race

package capture

// raceOn is whether the tests run under the race detector, which slows
// the parser tenfold: a test of what a read costs reads a smaller file there.
const raceOn = true
