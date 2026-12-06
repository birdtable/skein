package launcher

import "github.com/birdtable/go-console/shell"

// argvLine is argv as the one quoter writes it (#3522), or why it refused.
func argvLine(argv []string) string {
	line, err := shell.Quote(shell.POSIX, argv)
	if err != nil {
		return "refused: " + err.Error()
	}
	return line
}
