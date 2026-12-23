package cmd

// status's --format: which machine-readable shape --json prints.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/nearest"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// FormatSkein is what --json prints without --format.
const FormatSkein = "skein/v1"

// Formats are the names --format takes.
func Formats() []string { return []string{FormatSkein} }

// checkFormat is "" for a known --format, else the refusal.
func checkFormat(name string) string {
	if slices.Contains(Formats(), name) {
		return ""
	}
	msg := fmt.Sprintf("--format %q is not one status prints: %s", name, strings.Join(Formats(), ", "))
	if s := nearest.Name(name, Formats()); s != "" {
		msg += ". Did you mean " + s + "?"
	}
	return msg
}

// statusFormatted is status with a --format other than skein/v1: a refusal.
func statusFormatted(o StatusOptions) int {
	return ending.As(ending.Usage, ui.End(ui.Refused(checkFormat(o.Format))))
}
