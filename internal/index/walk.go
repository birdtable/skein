package index

import (
	"os"
	"path/filepath"
	"strings"
)

// Transcripts are the transcript files under each Claude config home
// in homes: each project folder's sessions and their subagents'.
func Transcripts(homes []string) []string {
	var out []string
	for _, h := range homes {
		root := filepath.Join(h, "projects")
		folders, _ := os.ReadDir(root)
		for _, d := range folders {
			if !d.IsDir() {
				continue
			}
			dir := filepath.Join(root, d.Name())
			es, _ := os.ReadDir(dir)
			for _, e := range es {
				switch {
				case !e.IsDir() && strings.HasSuffix(e.Name(), ".jsonl"):
					out = append(out, filepath.Join(dir, e.Name()))
				case e.IsDir():
					subs, _ := os.ReadDir(filepath.Join(dir, e.Name(), "subagents"))
					for _, s := range subs {
						if !s.IsDir() && strings.HasSuffix(s.Name(), ".jsonl") {
							out = append(out, filepath.Join(dir, e.Name(), "subagents", s.Name()))
						}
					}
				}
			}
		}
	}
	return out
}
