// Package contract holds the values other packages take from
// internal/domain/identity: an Identity and its five trailer keys. It
// imports nothing, so a feeder that reads trailers takes the names without
// the renderer.
package contract

// The five identity trailers D8 stamps on an agent's own commits (7.2): who
// made it, in which session, for which item, on which model, under which
// config version.
const (
	KeyAgent   = "Skein-Agent"
	KeySession = "Skein-Session"
	KeyItem    = "Skein-Item"
	KeyModel   = "Skein-Model"
	KeyConfig  = "Skein-Config"
)

// Keys are the five keys, in the order they are rendered.
func Keys() []string { return []string{KeyAgent, KeySession, KeyItem, KeyModel, KeyConfig} }

// An Identity is what the five trailers say, "" for one a commit does not
// carry.
type Identity struct {
	Agent, Session, Item, Model, Config string
}

// Get is the value under key, one of Keys, and false for any other key.
func (id Identity) Get(key string) (string, bool) {
	switch key {
	case KeyAgent:
		return id.Agent, true
	case KeySession:
		return id.Session, true
	case KeyItem:
		return id.Item, true
	case KeyModel:
		return id.Model, true
	case KeyConfig:
		return id.Config, true
	}
	return "", false
}

// Set puts v under key, one of Keys, and is false for any other key.
func (id *Identity) Set(key, v string) bool {
	switch key {
	case KeyAgent:
		id.Agent = v
	case KeySession:
		id.Session = v
	case KeyItem:
		id.Item = v
	case KeyModel:
		id.Model = v
	case KeyConfig:
		id.Config = v
	default:
		return false
	}
	return true
}
