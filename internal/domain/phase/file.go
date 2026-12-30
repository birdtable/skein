package phase

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// File is the phase file: which phase holds, since when, and the decision
// that put it there. Other keys are the project's and are ignored.
type File struct {
	Phase    string `json:"phase"`
	Since    string `json:"since,omitempty"`
	Decision string `json:"decision"`
	Why      string `json:"why,omitempty"`
	Rule     string `json:"rule,omitempty"`
}

// MaxFile is the most of a phase file read: a few lines.
const MaxFile = 64 << 10

// Parse is a phase file's bytes, checked against its rules.
func Parse(b []byte) (File, error) {
	if len(b) > MaxFile {
		return File{}, fmt.Errorf("the phase file is %d bytes, more than the %d skein reads", len(b), MaxFile)
	}
	var f File
	if err := json.Unmarshal(b, &f); err != nil {
		return File{}, fmt.Errorf("the phase file is not JSON: %w", err)
	}
	f.Phase, f.Decision = strings.TrimSpace(f.Phase), strings.TrimSpace(f.Decision)
	switch {
	case f.Phase == "":
		return File{}, errors.New("the phase file has no phase")
	case f.Decision == "":
		return File{}, errors.New("the phase file has no decision")
	}
	return f, nil
}
