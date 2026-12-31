package spec

import (
	"encoding/json"
	"errors"
	"time"
)

// DatabaseQuestionPath takes a Question and answers a QuestionAnswer. Anyone
// of the same user may ask.
const DatabaseQuestionPath = "/question"

// The names of the shared questions.
const (
	QuestionFleets   = "fleets"
	QuestionAgents   = "agents"
	QuestionAgent    = "agent"
	QuestionComputer = "computer"
	QuestionNeeds    = "needs"
	QuestionHistory  = "history"
	QuestionUsage    = "usage"
)

// ErrUnknownName refuses a question, a fleet or an agent nothing is named.
var ErrUnknownName = errors.New("unknown name")

// A Question is one shared question by name, with what it needs named.
type Question struct {
	Name    string    `json:"name"`
	Fleet   string    `json:"fleet,omitempty"` // agents, agent, history and usage
	Agent   string    `json:"agent,omitempty"` // agent
	Since   time.Time `json:"since,omitzero"`  // history; a day back when zero
	Actions []string  `json:"actions,omitempty"`
}

// QuestionCovers is what an answer is about, and what of that could not be
// read.
type QuestionCovers struct {
	Says   string           `json:"says"`
	Fleets []string         `json:"fleets,omitempty"` // those read
	Unread []QuestionUnread `json:"unread,omitempty"`
}

// QuestionUnread is a fleet whose database was not read: nothing of it is
// counted.
type QuestionUnread struct {
	Fleet string `json:"fleet"`
	Why   string `json:"why"`
}

// A QuestionAnswer is what one question read, as of when, and what it covers.
// The field its question fills is set; a row's own times say when it was
// written. A question that was not answered has Refused and nothing else.
type QuestionAnswer struct {
	Question string         `json:"question,omitempty"`
	AsOf     time.Time      `json:"as_of,omitzero"`
	Covers   QuestionCovers `json:"covers,omitzero"`

	Fleets   []FleetCounts     `json:"fleets,omitempty"`
	Agents   []AgentShown      `json:"agents,omitempty"`
	Computer *ComputerShown    `json:"computer,omitempty"`
	Needs    []FleetNeed       `json:"needs,omitempty"`
	History  []json.RawMessage `json:"history,omitempty"` // ledger lines, as sealed
	Usage    *FleetUsage       `json:"usage,omitempty"`

	Refused string `json:"refused,omitempty"`
	Unknown bool   `json:"unknown,omitempty"` // Refused is for a name nothing has
	// Standing is how good the answer is, read from the headers it came with.
	Standing DatabaseStanding `json:"-"`
}

// FleetCounts is one fleet's agents, counted.
type FleetCounts struct {
	Fleet  string         `json:"fleet"`
	Agents int            `json:"agents"`
	States map[string]int `json:"states"` // by domain/state's word; unread where none was read
	Needs  int            `json:"needs"`  // those that need a person
}

// A FleetNeed is one agent that needs a person.
type FleetNeed struct {
	Fleet string    `json:"fleet"`
	Agent string    `json:"agent"`
	Need  ShownNeed `json:"need"`
}

// ComputerShown is what is held of this computer.
type ComputerShown struct {
	Machine string        `json:"machine"`
	Held    []RoomHolding `json:"held,omitempty"`
	Fleets  int           `json:"fleets"` // those it lists
}
