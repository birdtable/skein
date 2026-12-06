// Package contract holds the values other packages take from internal/domain/guard:
// a Start, a Verdict, a Held process, a Fleet count and the Guard interface. It imports
// only the standard library and the kernel, so a caller that needs a guard's
// values never takes the guards with it, and the guard package re-exports none of them.
package contract
