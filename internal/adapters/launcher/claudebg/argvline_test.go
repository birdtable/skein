package claudebg

import "github.com/birdtable/go-shell/shell"

// argvLine is argv as the one quoter writes it, or why it refused.
func argvLine(argv []string) string {
	line, err := shell.Quote(shell.POSIX, argv)
	if err != nil {
		return "refused: " + err.Error()
	}
	return line
}
