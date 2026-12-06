# skein's style layer

go-console draws skein's terminal output: the session, questions, menus, the banner and
the frame that runs the command tree (`ui.Execute`), and paints help in skein's theme. What it draws in is skein's, and
lives here (#3460):

- `look.go`: the theme every command and the terminal app paint in, the words go-console
  says in skein's voice, the ground the colours are drawn for, and the error page a
  misread command line ends on.
- `ending.go`: the closing words, printed and painted through the session.
- `ui.go`: Die, Warn and Needed, and the next step under a failure, on the session's
  error stream; `Died` and `Ended` for the run log.
- `name.go`: Name, a name with its control characters shown.

A colour literal or an escape string stands nowhere else in the Go skein ships
(`TestNoColourLiteralStandsOutsideTheStyleLayer`), and Charm is imported here, under
`internal/surfaces/tui` and by the test tooling, never by a command (`.golangci.yml`'s
`charm-tui` row). No function here only passes a call on to go-console.
