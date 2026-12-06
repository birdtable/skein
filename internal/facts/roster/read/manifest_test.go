package read

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sample is the manifest the templates page holds, as it stands on the page.
func sample(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "docs", "templates.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(b), "```toml\n")
	body, _, closed := strings.Cut(rest, "```")
	if !ok || !closed {
		t.Fatal("the templates page holds no ```toml sample")
	}
	return body
}

// #2512. The sample manifest on the templates page parses with the Go type
// as it stands, and a key the format does not have is refused, named, with
// the key it may have meant; so is each value the page says is refused.
//
// What it costs when this fails: the page and the type that reads
// templates drift apart, or a typo in a template's manifest is read as the
// key left out, and a template is fetched unchecked.
func TestManifestSample(t *testing.T) {
	t.Parallel()
	text := sample(t)
	m, err := TemplateManifest([]byte(text))
	if err != nil {
		t.Fatalf("the templates page's sample does not parse: %v", err)
	}
	if m.Name != "small-team" || m.Version != "1.0.0" || m.RequiresSkein != ">=0.3.0" || len(m.Files) != 5 || m.Files[0].Path != "skein.toml" {
		t.Errorf("the sample read as %+v", m)
	}
	for _, c := range []struct{ name, from, to, want string }{
		{"a misspelt key", "requires_skein =", "require_skein =", "require_skein is not a manifest key. Did you mean requires_skein?"},
		{"a misspelt file key", `path = "README.md"`, `pth = "README.md"`, "files.pth is not a manifest key. Did you mean path?"},
		{"a key the format does not have", "version = ", "project = \"acme\"\nversion = ", "project is not a manifest key"},
		{"a version not X.Y.Z", `version = "1.0.0"`, `version = "1.0"`, `version "1.0" is not X.Y.Z`},
		{"a file outside the layout", `path = "cards/standdown.md"`, `path = "scripts/run.sh"`, `"scripts/run.sh" is not a place in a template's layout`},
		{"a short digest", strings.Repeat("b", 64), "bbbb", "the sha256 of README.md is not 64 lower-case hex digits"},
		{"a path twice", `path = "README.md"`, `path = "skein.toml"`, "skein.toml is listed twice"},
		{"no roster", `path = "skein.toml"`, `path = "agents/builder.toml"`, "the files name no skein.toml"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bad := strings.Replace(text, c.from, c.to, 1)
			if bad == text {
				t.Fatalf("%q is not in the sample", c.from)
			}
			_, err := TemplateManifest([]byte(bad))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%v, want it to say %q", err, c.want)
			}
		})
	}
}
