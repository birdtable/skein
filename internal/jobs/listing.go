package jobs

// What skein job says of a queue's holders and waiters: the line a waiter
// reads, and every command masked before it is held or listed.

import (
	"crypto/sha256"
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/dustin/go-humanize"
	"github.com/dustin/go-humanize/english"
)

// QueuedLine is a wait for a slot of job as the waiter reads it: its
// place among the waiters, as skein job counts it, and who is ahead,
// holding or waiting, since when. A wait is not
// a refusal: the command starts by itself when its turn comes.
func QueuedLine(job, project string, held, ahead []Holder) string {
	who := func(h Holder) string {
		if h.Agent != "" && h.Project == project {
			return h.Agent
		}
		return h.Who()
	}
	var behind []string
	for _, h := range held {
		behind = append(behind, fmt.Sprintf("%s (started %s)", who(h), clock.HM(h.Since)))
	}
	for _, h := range ahead {
		behind = append(behind, fmt.Sprintf("%s (queued %s)", who(h), clock.HM(h.Since)))
	}
	if len(behind) == 0 {
		behind = []string{"a holder that just let it go"}
	}
	return fmt.Sprintf("%s: queued %s, behind %s. It starts by itself when its turn comes", job, humanize.Ordinal(len(ahead)+1), strings.Join(behind, ", "))
}

// MaskedCommand is argv as a slot holds it and skein job lists it: joined,
// with every secret redact's rules take out masked, and how many they took
// out. The command runs with argv as given; only what is held and listed
// is masked, since every agent on the machine can read a slot file.
func MaskedCommand(argv []string) (string, int) {
	s := strings.Join(argv, " ")
	return redact.Shapes().String(s), len(redact.Scan(s))
}

// MaskQueues masks each holder's and waiter's command in qs, as
// MaskedCommand does, and is how many secrets it took out: a slot file an
// older binary wrote holds its command raw until the slot is released.
func MaskQueues(qs []Queue) int {
	n := 0
	for _, q := range qs {
		for _, hs := range [][]Holder{q.Status.Holders, q.Status.Waiting} {
			for i := range hs {
				var m int
				hs[i].Command, m = MaskedCommand([]string{hs[i].Command})
				n += m
			}
		}
	}
	return n
}

// Masks masks the commands of one look at the queues after another, and
// masks no command again that the look before held: a queue's commands stand
// from look to look, and a mask runs every secret rule over one. It keeps
// each masked text by a digest of the raw one, never the raw one, and for the
// last look's commands alone, so it holds no more than the queues do. The
// zero value is ready; one goroutine uses it.
type Masks struct {
	// Mask is how a command is masked, nil for redact's rules: a test's count.
	Mask   func(string) string
	kept   map[[sha256.Size]byte]string
	looked map[[sha256.Size]byte]string
}

// Look masks each holder's and waiter's command in qs, as MaskedCommand
// does, and forgets every command qs does not hold.
func (m *Masks) Look(qs []Queue) {
	m.looked = map[[sha256.Size]byte]string{}
	for _, q := range qs {
		for _, hs := range [][]Holder{q.Status.Holders, q.Status.Waiting} {
			for i := range hs {
				hs[i].Command = m.masked(hs[i].Command)
			}
		}
	}
	m.kept, m.looked = m.looked, nil
}

func (m *Masks) masked(raw string) string {
	key := sha256.Sum256([]byte(raw))
	text, ok := m.looked[key]
	if !ok {
		text, ok = m.kept[key]
	}
	if !ok {
		mask := m.Mask
		if mask == nil {
			mask = redact.Shapes().String
		}
		text = mask(raw)
	}
	m.looked[key] = text
	return text
}

// MaskedNote says how many secrets a job's command, or a listing, had masked.
func MaskedNote(n int) string {
	return english.Plural(n, "secret", "secrets") + " masked in the command the slot holds and skein job lists"
}
