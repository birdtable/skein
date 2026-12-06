package machine

import "os"

// AppendLine adds line to the file at path, which must exist already: it is
// another program's file (hatch's HATCH_BUDGET_CLOCK, #3596), so skein never
// creates it nor truncates it, and only adds to its end.
func AppendLine(path, line string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0) //nolint:gosec // the path the caller's environment names
	if err != nil {
		return err
	}
	_, err = f.WriteString(line + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}
