package spec

// ContractVersion is skein's hook and brief contract version: bumped by any
// change to what `skein hook claude` reads or writes, or
// to the brief's shape. The launch hands it to the session as SKEIN_CONTRACT
// and the brief carries it; a hook of another version refuses the event.
// It is 2 since the brief drops what does not fit its cap and says what it
// dropped and why (brief.Contract says what each version changed).
const ContractVersion = 2

// DoorVersion is the door's own number: every message skein-engine's socket
// takes and gives carries it, the engine refuses an ask of another and the
// client an answer of another. It moves apart from ContractVersion, so a new
// door refuses no hook event of a session briefed before it. Each message's
// shape is pinned in testdata/door, and door.sum holds one line per number
// with the digest of those files: a changed message lands with a new line
// and this number raised to it.
const DoorVersion = 5
