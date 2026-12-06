//go:build race

package repo

// raceOn is whether the tests run under the race detector, which slows
// every instrumented scan tenfold: a test that holds nothing about
// goroutines runs a smaller sample there, or not at all, and plain `make
// test` runs it whole (#328, after #319).
const raceOn = true
