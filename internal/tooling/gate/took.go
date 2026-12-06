package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// A stage is one key of a proof's line and the members whose slowest it times.
type stage struct {
	name string
	ids  []string
}

// stagesOf reads "name:id,id" words, and false for one that is not.
func stagesOf(words []string) ([]stage, bool) {
	var ss []stage
	for _, w := range words {
		name, ids, ok := strings.Cut(w, ":")
		if !ok || name == "" || ids == "" {
			return nil, false
		}
		ss = append(ss, stage{name, strings.Split(ids, ",")})
	}
	return ss, len(ss) > 0
}

// took is one stage of a proof's line (#3838, #3845): the seconds the slowest of its members
// took, from the start each noted to its result, ? when one left no result, and whether one
// was red, skipped or left no result.
func took(out string, ids []string) (string, bool) {
	most, unknown, red := int64(0), false, false
	for _, id := range ids {
		r := resultOf(out, id)
		red = red || !r.ran || r.exit != 0
		s, ok := readIn(out, id+".start")
		start, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
		info, serr := os.Stat(filepath.Join(out, id+".rc"))
		if !ok || err != nil || serr != nil {
			unknown = true
			continue
		}
		most = max(most, info.ModTime().Unix()-start)
	}
	if unknown {
		return "?", red
	}
	return strconv.FormatInt(most, 10), red
}

// stages prints each stage's seconds as key=value, a line, for proof-go's line; a red stage
// is named and the exit is 1, so no tree with a red tier reads proven.
func stages(out string, words []string, o, e *lines) int {
	ss, ok := stagesOf(words)
	if !ok {
		e.f("gate stages: name each stage as <name>:<member>[,<member>...]\n")
		return 2
	}
	var kv, red []string
	for _, s := range ss {
		secs, r := took(out, s.ids)
		kv = append(kv, s.name+"="+secs)
		if r {
			red = append(red, s.name)
		}
	}
	if len(red) > 0 {
		e.f("gate stages: red: %s\n", strings.Join(red, ", "))
		return 1
	}
	o.f("%s\n", strings.Join(kv, " "))
	return 0
}

// proofMac prints the Mac proof's last line (#3838), key=value for the verdict to quote: the
// wall time since gate -out dir start proof-mac, the load it started at, each stage's
// seconds and the red stages, or none. It writes the line to dir/proof-mac.line, and the exit
// is 1 when a stage is red.
func proofMac(out, dir, load string, words []string, o, e *lines) int {
	ss, ok := stagesOf(words)
	if !ok {
		e.f("gate proof-mac: name each stage as <name>:<member>[,<member>...]\n")
		return 2
	}
	wall := "?"
	if s, ok := readIn(dir, "proof-mac.start"); ok {
		if n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
			wall = strconv.FormatInt(time.Now().Unix()-n, 10)
		}
	}
	var line strings.Builder
	line.WriteString("proof-mac: wall=" + wall + "s load=" + load)
	var red []string
	for _, s := range ss {
		secs, r := took(out, s.ids)
		line.WriteString(" " + s.name + "=" + secs + "s")
		if r {
			red = append(red, s.name)
		}
	}
	if len(red) == 0 {
		line.WriteString(" red=none")
	} else {
		line.WriteString(" red=" + strings.Join(red, ","))
	}
	if err := writeIn(dir, "proof-mac.line", line.String()+"\n"); err != nil {
		e.f("gate proof-mac: %v\n", err)
		return 1
	}
	o.f("%s\n", line.String())
	if len(red) > 0 {
		return 1
	}
	return 0
}

// elapsed prints the whole seconds since the start noted for id.
func elapsed(out, id string, o, e *lines) int {
	s, ok := readIn(out, id+".start")
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if !ok || err != nil {
		e.f("gate elapsed: %s noted no start\n", id)
		return 1
	}
	o.f("%d\n", time.Now().Unix()-n)
	return 0
}
