package main

// The Superset launcher (#783), recorded, and the views' terminal titles,
// Superset's, each snapshot they run recorded.

import (
	"github.com/birdtable/skein/internal/adapters/launcher/superset"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/view/read"
)

// titlesLink is how the edges table lists the view's reading of
// Superset's terminal titles: named here, where the adapter is wired, so
// app/edges names no launcher.
func titlesLink() edges.Link {
	return edges.Link{
		Adapter:   "superset/titles",
		Direction: "local exec and files",
		Protocol:  "process: superset snapshot --json",
		R9:        "open: titles unread add no description to the view's outside sessions",
	}
}

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	var own spec.Launchers
	if err := superset.Register(&own); err != nil {
		panic(err)
	}
	wireLaunchers(&own)
	run, err := edges.WrapTitles(superset.Exec, recorder, titlesLink())
	if err != nil {
		panic(err)
	}
	read.Terminals = (&superset.Titles{Run: run, TTL: superset.TitlesTTL}).Get
}
