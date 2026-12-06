package otlp

import (
	"bytes"
	"strings"
	"testing"
)

const marker = "CONTENT-MARKER-7f3a9c"

// secretShape is a made-up secret's shape, built at run time so no rule over the repo's text
// matches it: a prefix, a long run of key characters.
func secretShape() string { return "acme" + "_key_" + strings.Repeat("Q7x", 12) }

// contentFixture is the golden fixture with content in every column that holds it, in every
// record class: full and redacted and pointer carry the marker and the secret, hash carries a
// digest of its own.
func contentFixture() (Run, []APICall, []ToolCall) {
	r, calls, tools := fixture()
	text := "please " + marker + " and use " + secretShape()
	calls[1].Prompt = NewContent(ContentFull, text, "")
	calls[0].Prompt = NewContent(ContentRedacted, text, "sha256:must-not-leave-redacted")
	tools[1].Input = NewContent(ContentFull, `{"command":"echo `+marker+" "+secretShape()+`"}`, "")
	tools[1].Output = NewContent(ContentRedacted, marker+" "+secretShape(), "sha256:must-not-leave-redacted")
	tools[0].Input = NewContent(ContentHash, marker+secretShape(), "sha256:1111aaaa")
	tools[0].Output = NewContent(ContentPointer, marker+secretShape(), "sha256:must-not-leave-pointer")
	return r, calls, tools
}

// TestNoContentLeaves holds that no prompt, tool input or tool output text is in any byte of the
// payload, whatever its record class, and that a hash-class field exports its digest and a
// redacted one nothing at all.
//
// What it costs when this fails: a prompt or a command line, with what a person typed into it,
// goes to a collector skein does not run.
func TestNoContentLeaves(t *testing.T) {
	t.Parallel()
	r, calls, tools := contentFixture()
	body, err := Spans(r, calls, tools)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{marker, secretShape(), "echo ", "please", "must-not-leave"} {
		if bytes.Contains(body, []byte(leak)) {
			t.Errorf("the payload holds %q, which is content", leak)
		}
	}
	got := map[string]string{}
	for _, s := range decode(t, body) {
		for _, a := range s.Attrs {
			switch {
			case a.Value.String != nil:
				got[s.Name+" "+a.Key] = *a.Value.String
			case a.Value.Int != nil:
				got[s.Name+" "+a.Key] = *a.Value.Int
			}
		}
	}
	if d := got["execute_tool mcp__fs__read skein.tool.input.digest"]; d != "sha256:1111aaaa" {
		t.Errorf("a hash-class input exported %q, want its own digest", d)
	}
	if _, ok := got["execute_tool mcp__fs__read skein.tool.input.size"]; ok {
		t.Error("a hash-class input exported a size it does not hold")
	}
	if d := got["execute_tool Bash skein.tool.input.digest"]; !strings.HasPrefix(d, "sha256:") || len(d) != len("sha256:")+64 {
		t.Errorf("a full-class input exported %q, want the digest of its text", d)
	}
	if got["execute_tool Bash skein.tool.input.size"] == "" || got["chat claude-sonnet-5-5 skein.prompt.size"] == "" {
		t.Error("a full-class field exported no size")
	}
	for k := range got {
		if strings.HasPrefix(k, "execute_tool Bash skein.tool.output.") || strings.HasPrefix(k, "execute_tool mcp__fs__read skein.tool.output.") {
			t.Errorf("a redacted or pointer output exported %s", k)
		}
	}
}

// TestEveryKeyHasAClassThatMayLeave holds the structural half: every key in names.go has a class
// of the four that may leave, and the class of a key the encoder cannot take is an error. A
// metric's keys (#2599) are held the same, as they are rows of the same table.
func TestEveryKeyHasAClassThatMayLeave(t *testing.T) {
	t.Parallel()
	for _, n := range Names() {
		c, ok := ClassOf(n.Key)
		if !ok {
			t.Errorf("%s has no class in redact.go", n.Key)
			continue
		}
		if c != ClassNumber && c != ClassBool && c != ClassIdent && c != ClassDigest {
			t.Errorf("%s has class %q, which may not leave", n.Key, c)
		}
	}
	var a attrs
	a.str("skein.tool.input.digest", "x") // a digest key through the ident setter
	if a.err == nil || len(a.list) != 0 {
		t.Error("a key of another class was taken")
	}
	var b attrs
	b.str("skein.tool.input", marker) // a key that does not exist
	if b.err == nil || len(b.list) != 0 {
		t.Error("an unclassed key was taken")
	}
}
