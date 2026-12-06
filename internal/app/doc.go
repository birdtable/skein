// Package app is the application layer: what a command, a route or a hook
// event asks for, done once. An application package imports the domain, the
// facts and the kernel, and reaches an adapter only through an interface
// in kernel/spec that cmd/skein registered, never by its package.
//
// The moves bring the application here one package at a time; until then
// the layer test in internal/tooling/repo places it by its legacy map.
package app
