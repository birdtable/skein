// Package domain is the layer of decisions, pure. A domain
// package imports the kernel and others in the domain, and nothing else:
// no file, no program, no network, no store and no time.Now. It takes
// facts as values and returns decisions, with a clock passed in.
//
// The moves bring the domain here one package at a time; until then the layer test in internal/tooling/repo places it by its
// legacy map.
package domain
