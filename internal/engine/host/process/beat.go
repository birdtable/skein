package process

// When the engine was last up: a file in its state, which a command reads
// once the engine is down.

import (
	"path/filepath"
	"time"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// beating writes in folder that the engine is up, now and every
// spec.EngineBeatEvery, until the returned stop is called, which writes it
// once more, and calls also at each of these. The first write that fails is
// said, and the engine goes on (R9).
func beating(folder string, now func() time.Time, say func(string, ...any), also func()) (stop func()) {
	said := false
	beat := func() {
		at := []byte(now().UTC().Format(time.RFC3339) + "\n")
		err := write.File(filepath.Join(folder, spec.EngineBeatFile), at, write.Mode(0o600))
		if err != nil && !said && say != nil {
			said = true
			say("could not write when the engine was last up: %v", err)
		}
		also()
	}
	beat()
	done, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		tick := time.NewTicker(spec.EngineBeatEvery)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				beat()
			}
		}
	}()
	return func() {
		close(done)
		<-ended
		beat()
	}
}
