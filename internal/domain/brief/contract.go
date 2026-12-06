package brief

// The contract between a launch, its hooks and the brief: the version the
// launch hands the session as SKEIN_CONTRACT, the brief carries on its
// contract line, and every hook compares with its own before it reads an
// event. A hook of another version records contract.mismatch and drops the
// event, and a closed guard refuses.

import "github.com/birdtable/skein/internal/kernel/spec"

// Contract is skein's hook and brief contract version: spec.ContractVersion.
// Each version is a shape of the brief and of what the hooks read:
//
//   - 1: the brief as the first release wrote it, whole or not at all.
//   - 2: the brief under its cap drops what does not fit, an instruction cut
//     with how much is left out and where, and says what it dropped and why
//     (Capped's Dropped). A hook built for 1 reads a brief it was not built
//     for, so the version moves.
const Contract = spec.ContractVersion
