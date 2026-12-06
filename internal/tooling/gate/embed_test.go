package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
)

// TestEmbedNeverLeavesTheBinarysFolderShortOfAFile holds what drain 25s's
// race member lacked: a binary built while embed writes the page reads every
// file the page keeps, whole, at every moment, and nothing of embed's own lands
// in the folder go:embed all:dist carries.
func TestEmbedNeverLeavesTheBinarysFolderShortOfAFile(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	site, web := filepath.Join(root, "site"), filepath.Join(root, "web")
	dist := filepath.Join(web, "dist")
	page := func(dir, version string, assets ...string) {
		for _, f := range append([]string{"index.html", "project.html"}, assets...) {
			p := filepath.Join(dir, f)
			if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, bytes.Repeat([]byte(version+" "+f+"\n"), 2000), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Many assets that sort before index.html, so a folder emptied first stays
	// without it for as long as they take to copy.
	var assets []string
	for i := range 300 {
		assets = append(assets, fmt.Sprintf("_astro/a%03d.js", i))
	}
	page(site, "new", assets...)
	page(dist, "old", "_astro/gone.js", "old/only.css")
	if err := os.WriteFile(filepath.Join(dist, "placeholder.txt"), []byte("kept\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	whole := map[string]bool{}
	for _, v := range []string{"old", "new"} {
		for _, f := range []string{"index.html", "project.html"} {
			whole[string(bytes.Repeat([]byte(v+" "+f+"\n"), 2000))] = true
		}
	}

	done := make(chan struct{})
	var wg sync.WaitGroup
	var short []string
	wg.Go(func() {
		for {
			select {
			case <-done:
				return
			default:
			}
			for _, f := range []string{"index.html", "project.html", "placeholder.txt"} {
				b, err := os.ReadFile(filepath.Join(dist, f))
				if err != nil || f != "placeholder.txt" && !whole[string(b)] {
					short = append(short, fmt.Sprintf("%s: %d bytes, %v", f, len(b), err))
					return
				}
			}
			top, _ := os.ReadDir(dist)
			for _, d := range top {
				if !slices.Contains([]string{"index.html", "project.html", "placeholder.txt", "_astro", "old"}, d.Name()) {
					short = append(short, "a file of embed's own in dist: "+d.Name())
					return
				}
			}
		}
	})
	for range 5 {
		if code := embed(site, dist, &lines{w: io.Discard}, &lines{w: io.Discard}); code != 0 {
			t.Fatalf("embed ended %d", code)
		}
	}
	close(done)
	wg.Wait()
	if len(short) > 0 {
		t.Fatalf("a build reading %s while embed ran would have missed a file: %v", dist, short)
	}

	var got []string
	_ = filepath.WalkDir(dist, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dist, p)
			got = append(got, filepath.ToSlash(rel))
		}
		return err
	})
	want := append([]string{"index.html", "placeholder.txt", "project.html"}, assets...)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("dist holds %d files, want the new page's %d and placeholder.txt; extra or missing: %v", len(got), len(want), diff(got, want))
	}
	if _, err := os.Stat(filepath.Join(dist, "old")); !os.IsNotExist(err) {
		t.Errorf("the old page's folder is still in dist: %v", err)
	}
	if left, _ := os.ReadDir(web); len(left) != 1 {
		t.Errorf("embed left its staging folder beside dist: %v", left)
	}
}

// diff is what one sorted list holds and the other lacks.
func diff(a, b []string) []string {
	var out []string
	for _, x := range a {
		if !slices.Contains(b, x) {
			out = append(out, "+"+x)
		}
	}
	for _, x := range b {
		if !slices.Contains(a, x) {
			out = append(out, "-"+x)
		}
	}
	return out
}
