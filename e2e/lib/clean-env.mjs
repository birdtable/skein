// cleanEnv is env without the run's own SKEIN_ and GIT_ variables, as the Go tests' testkit.Clean
// hands a child: a journey started from an agent's session keeps SKEIN_AGENT out of the skein it
// starts, which refuses an agent's `engine web`. A run sets the ones it needs after the spread.

export const cleanEnv = (env = process.env) => Object.fromEntries(Object.entries(env).filter(([k]) => !/^(SKEIN|GIT)_/.test(k)))
