package spool

import (
	"bytes"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// TestTheShimsLinesAreForgeCalls: each line the forge's shim wrote with an
// agent and a metered API is a forge call, and is not a hook event; one
// with no agent, an API the index would refuse, or another src is none
// (#3586).
//
// What it costs when this fails: an agent's calls of the forge never reach
// the index, so status names no spender; or a line the table refuses
// stops every round of the index.
func TestTheShimsLinesAreForgeCalls(t *testing.T) {
	t.Parallel()
	forge := func(n int, agent, api string, write bool, src string) []byte {
		b, err := Encode(Event{V: Version, ID: fmt.Sprint(n), TS: day0.Add(time.Duration(n) * time.Second), Project: "acme",
			Agent: agent, Kind: ForgeCall, Src: src, Data: map[string]any{KeyForgeAPI: api, KeyForgeWrite: write}})
		if err != nil {
			t.Fatal(err)
		}
		return append(b, '\n')
	}
	var b bytes.Buffer
	b.Write(line(t, SessionStart, "s1", 0, nil))
	b.Write(forge(1, "builder-2", spec.ForgeREST, false, SrcForge))
	b.Write(forge(2, "builder-2", spec.ForgeGraphQL, true, SrcForge))
	b.Write(forge(3, "", spec.ForgeREST, false, SrcForge))        // no agent
	b.Write(forge(4, "builder-2", "soap", false, SrcForge))       // no metered API
	b.Write(forge(5, "builder-2", spec.ForgeREST, false, "hook")) // not the shim's
	dir := t.TempDir()
	write(t, filepath.Join(dir, "2026-10-21.jsonl"), b.Bytes())
	s := newStore()
	fed(t, s, dir)
	want := []fact.ForgeCall{
		{Project: "acme", Agent: "builder-2", API: spec.ForgeREST, At: day0.Add(time.Second)},
		{Project: "acme", Agent: "builder-2", API: spec.ForgeGraphQL, Write: true, At: day0.Add(2 * time.Second)},
	}
	if len(s.forge) != len(want) {
		t.Fatalf("forge calls = %+v, want %+v", s.forge, want)
	}
	for i, w := range want {
		got := s.forge[i]
		got.Offset = 0
		if !got.At.Equal(w.At) {
			t.Errorf("forge call %d at %v, want %v", i, got.At, w.At)
		}
		got.At = w.At
		if got != w {
			t.Errorf("forge call %d = %+v, want %+v", i, got, w)
		}
	}
	if len(s.events) != 1 {
		t.Errorf("events = %+v, want the session start alone", s.events)
	}
}
