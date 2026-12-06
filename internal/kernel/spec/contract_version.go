package spec

// ContractVersion is skein's hook and brief contract version: bumped by any
// change to what `skein hook claude` reads or writes, or
// to the brief's shape. The launch hands it to the session as SKEIN_CONTRACT
// and the brief carries it; a hook of another version refuses the event.
// It is 2 since the brief drops what does not fit its cap and says what it
// dropped and why (brief.Contract says what each version changed).
const ContractVersion = 2
