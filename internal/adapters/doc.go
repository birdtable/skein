// Package adapters is the outermost layer: one directory per external thing
// skein reaches (a runtime, a launcher, ps, git, a forge, the operator's
// channel), each the only package that names it. An adapter imports
// the kernel and nothing else of skein's: what two adapters share is a
// type in kernel/spec, so each stands alone, and cmd/skein registers it
// in kernel/seam.
//
// The moves bring the adapters here one at a time; until then the layer
// test in internal/tooling/repo places them by its legacy map.
package adapters
