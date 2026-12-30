package spec

// What a session's start puts in its context before any work, as far as the
// runtime can read it: its plugins, the skills of its config home, and the
// parts that are the runtime's own and not published, each said to be
// unread, never 0 (R5). skein agent brief --size reads them beside skein's own
// brief and skills.

// A ContextPart is one part of a start's context.
type ContextPart struct {
	// Name is what the part is, as a person reads it.
	Name string `json:"name"`
	// Bytes is what the part adds to the context, where Read.
	Bytes int64 `json:"bytes"`
	// Read is false where the part's size could not be read; Why then says
	// why, and Bytes is not a size.
	Read bool   `json:"read"`
	Why  string `json:"why,omitempty"`
	// Items are what the part holds, each plugin or skill by its name, with
	// those the session would not load marked so.
	Items []string `json:"items,omitempty"`
	// Cut is the roster key that cuts the part, "" where none does.
	Cut string `json:"cut,omitempty"`
}

// A StartContextReader reads the parts a start in s's config home and
// folder puts in the context, with s's allow-lists applied.
type StartContextReader interface {
	StartContext(s SettingsSpec) []ContextPart
}

// RuntimeStartContext is the start-context reader of the runtime called
// name, or ErrNotRegistered naming both.
func (l *Launchers) RuntimeStartContext(name string) (StartContextReader, error) {
	return runtimeCap(l, name, "start context", func(c RuntimeCaps) StartContextReader { return c.StartContext })
}
