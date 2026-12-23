package spec

import "time"

// EngineEndLimit is the longest an Engine told to end has, its loops, its
// side jobs and its databases' closes together: past it the Engine says what
// it still waits for and ends its process without them. It is over what each
// of them has by itself: a loop's 30 s and 5 s more for an act in flight,
// then the closes' 4 s.
const EngineEndLimit = 40 * time.Second

// EngineStopWait is how long skein engine stop and restart wait for an
// Engine that took the stop to be gone: past EngineEndLimit by what the
// Engine needs to write its stacks and end its process.
const EngineStopWait = EngineEndLimit + 5*time.Second
