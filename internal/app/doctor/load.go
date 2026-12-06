package doctor

import "strings"

// FailedFile is the file whose load failed: machine.toml when the error names
// it (a stale key there fails every project), else the roster. Blaming
// skein.toml for machine.toml's key sent the reader to the wrong file (B-645).
func FailedFile(err error, roster, machine string) string {
	if machine != "" && strings.Contains(err.Error(), machine) {
		return machine
	}
	return roster
}

// FirstLine is s up to its first line break: check's words for the failure.
func FirstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}
