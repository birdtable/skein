package spec

import (
	"encoding/json"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
)

// Two values hold what their JSON leaves out and the database's answer
// depends on, so the messages carry it beside them: a file's first bytes,
// and a report's transcript paths, which no client of the door is told.
type (
	databaseFileID struct {
		ID   transcriptfact.FileID
		Head []byte
	}
	databaseReport struct {
		Agents      []ReportAgent
		Transcripts []string
	}
)

// WriteDatabaseValue is an argument or a result of a message as it is sent.
func WriteDatabaseValue(v any) (json.RawMessage, error) {
	switch x := v.(type) {
	case transcriptfact.FileID:
		v = databaseFileID{ID: x, Head: x.FirstBytes()}
	case []ReportAgent:
		r := databaseReport{Agents: x}
		for _, a := range x {
			for _, s := range a.Sessions {
				r.Transcripts = append(r.Transcripts, s.Transcript)
			}
		}
		v = r
	}
	return json.Marshal(v)
}

// ReadDatabaseValue reads into into what WriteDatabaseValue wrote.
func ReadDatabaseValue(raw json.RawMessage, into any) error {
	switch x := into.(type) {
	case *transcriptfact.FileID:
		var f databaseFileID
		if err := json.Unmarshal(raw, &f); err != nil {
			return err
		}
		*x = f.ID.WithFirstBytes(f.Head)
		return nil
	case *[]ReportAgent:
		var r databaseReport
		if err := json.Unmarshal(raw, &r); err != nil {
			return err
		}
		paths := r.Transcripts
		for _, a := range r.Agents {
			for i := range a.Sessions {
				if len(paths) > 0 {
					a.Sessions[i].Transcript, paths = paths[0], paths[1:]
				}
			}
		}
		*x = r.Agents
		return nil
	}
	return json.Unmarshal(raw, into)
}
