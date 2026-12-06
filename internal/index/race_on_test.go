//go:build race

package index

// raceOn is whether the tests run under the race detector, which slows
// the instrumented parser and driver tenfold: a test that holds nothing
// about goroutines runs a smaller sample there (#314).
const raceOn = true
