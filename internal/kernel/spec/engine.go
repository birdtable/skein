package spec

// EngineUp is skein-engine's answer to "are you up", asked on its socket:
// the contract it speaks, ContractVersion. It is the one number the socket's
// messages carry.
type EngineUp struct {
	Contract int `json:"contract"`
}
