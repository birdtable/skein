package proc

import (
	"context"
	"os"
	"time"

	gp "github.com/birdtable/go-proc/proc"
)

// selfOutput is the most a run of skein's own command may write a stream.
const selfOutput = 4 << 20

// Self runs program, skein's own, once with args as a person's terminal
// would, in this process's folder and environment, and hands back what it
// wrote and its exit. It reads nothing, so no question waits on a person.
func Self(ctx context.Context, program string, args []string, within time.Duration) (stdout, stderr string, code int, err error) {
	r, err := gp.Run(ctx, selfCmd(program, args, within))
	return string(r.Stdout), string(r.Stderr), r.Code, err
}

// selfCmd is how Self runs program. AllowBreakaway lets an Engine or a session
// host the command starts leave the run's Windows job, which ends with it.
func selfCmd(program string, args []string, within time.Duration) gp.Cmd {
	return gp.Cmd{
		Path: program, Args: args, Timeout: within, MaxOutput: selfOutput, AllowBreakaway: true,
		Env: os.Environ(), //nolint:forbidigo // skein's own command gets its caller's environment, whole
	}
}
