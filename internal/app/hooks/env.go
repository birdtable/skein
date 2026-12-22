package hooks

import "github.com/birdtable/skein/internal/app/hookask"

// Env is who the session is: hookask's, which the small hook program reads
// too.
type Env = hookask.Env

// EnvContract and EnvRun are hookask's: the variables a launch carries
// skein's contract version and its run id in.
const (
	EnvContract = hookask.EnvContract
	EnvRun      = hookask.EnvRun
)

// EnvFrom reads Env through get, os.Getenv in the binary.
func EnvFrom(get func(string) string) Env { return hookask.EnvFrom(get) }
