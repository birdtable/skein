// Package surfaces is the outer layer people meet: the CLI, the hook's edge and the
// view, which render and never decide. A surface imports the
// application, the domain's types and the kernel, and never a store or an
// adapter.
//
// The moves bring the surfaces here one package at a time; until then the
// layer test in internal/tooling/repo places them by its legacy map.
package surfaces
