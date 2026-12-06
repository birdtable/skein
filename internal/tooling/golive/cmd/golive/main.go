// Command golive runs the one-way link check (internal/tooling/golive, #3576).
package main

import (
	"context"
	"os"
	"time"

	"github.com/birdtable/skein/internal/tooling/golive"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	code := golive.Run(ctx, golive.Hosts{Web: "https://github.com", API: "https://api.github.com"},
		os.Args[1:], os.Getenv("SKEIN_PRIVATE_REPO"), os.Stdout, os.Stderr)
	cancel()
	os.Exit(code)
}
