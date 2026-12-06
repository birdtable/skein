// Package contract is a planted domain contract that imports another
// domain's inside, for TestAContractImportsOnlyTheKernel to find.
package contract

import (
	_ "context" // the standard library is allowed

	_ "github.com/birdtable/skein/internal/domain/state" // another domain: refused
	_ "github.com/birdtable/skein/internal/kernel/spec"  // the kernel: allowed
)
