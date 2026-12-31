package spec

import (
	"bufio"
	"crypto/sha256"
	"encoding"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// doorPins is the folder of the door's pinned messages, and doorNumbers the
// file of its numbers, one line each: the number and the digest of the
// pinned files it was given for.
const (
	doorPins    = "testdata/door"
	doorNumbers = "door_numbers.txt"
)

// Every path of the door has its ask and its answer pinned in a file, each
// file is what the contract's type says today, and the door's number is the
// last line of door_numbers.txt, whose digest is the files'.
//
// What it costs when this fails: a message of the door changes shape and
// lands with the door's number unmoved, so an engine and a skein of the same
// number read each other's messages wrong instead of refusing them.
func TestEveryDoorMessageIsPinned(t *testing.T) {
	t.Parallel()
	pinMessages(t)
	theNumberIsTheLastLines(t)
}

// pinMessages holds each pinned file to its type, writing them first under
// SKEIN_GOLDEN=write.
func pinMessages(t *testing.T) {
	t.Helper()
	write := os.Getenv("SKEIN_GOLDEN") == "write"
	want := map[string]string{}
	for _, m := range DoorMessages() {
		want[pinName(m, "ask")] = shapeOf(m.Ask)
		answer := shapeOf(m.Answer)
		if m.Also != nil {
			answer += "while it waits:\n" + shapeOf(m.Also)
		}
		want[pinName(m, "answer")] = answer
	}
	want["refusal"] = shapeOf(EngineRefusal{})
	if write {
		if err := os.RemoveAll(doorPins); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(doorPins, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, shape := range want {
			if err := os.WriteFile(filepath.Join(doorPins, name), []byte(shape), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	got := readPins(t)
	for name, shape := range want {
		switch on, ok := got[name]; {
		case !ok:
			t.Errorf("%s/%s is missing: SKEIN_GOLDEN=write go test -run %s ./internal/kernel/spec writes it, and raises nothing", doorPins, name, t.Name())
		case on != shape:
			t.Errorf("%s/%s differs from its type; the type says:\n%s", doorPins, name, shape)
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("%s/%s pins no path of the door", doorPins, name)
		}
	}
}

// Every path the contract names is a path of the door, with its messages.
//
// What it costs when this fails: a new call on the socket has no pinned
// message, so its shape moves without the door's number.
func TestEveryDoorPathHasItsMessages(t *testing.T) {
	t.Parallel()
	listed := map[string]bool{}
	for _, m := range DoorMessages() {
		if listed[m.Method+" "+m.Path] {
			t.Errorf("%s %s is listed twice", m.Method, m.Path)
		}
		listed[m.Method+" "+m.Path] = true
		listed[m.Path] = true
		if m.Answer == nil {
			t.Errorf("%s %s answers nothing", m.Method, m.Path)
		}
	}
	for name, path := range pathConstants(t) {
		if !listed[path] {
			t.Errorf("%s (%s) is a path of the door with no messages in DoorMessages", name, path)
		}
	}
}

// theNumberIsTheLastLines holds DoorVersion to the last line of its
// numbers, the lines to counting up from 1, and the last line's digest to
// the pinned files'. Under SKEIN_GOLDEN=write a digest that moved takes a
// new line, and DoorVersion is then raised by hand. The earlier lines stay as
// main has them: internal/tooling/repo's TestTheDoorNumbersOnlyGrow holds
// them to the file at the fork point, so a line is never rewritten.
func theNumberIsTheLastLines(t *testing.T) {
	t.Helper()
	digest := pinsDigest(t)
	lines := numberLines(t)
	if os.Getenv("SKEIN_GOLDEN") == "write" && (len(lines) == 0 || lines[len(lines)-1].digest != digest) {
		next := 1
		if len(lines) > 0 {
			next = lines[len(lines)-1].number + 1
		}
		f, err := os.OpenFile(doorNumbers, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fmt.Fprintf(f, "%d %s\n", next, digest); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		lines = numberLines(t)
	}
	if len(lines) == 0 {
		t.Fatalf("%s holds no line", doorNumbers)
	}
	for i, l := range lines {
		if l.number != i+1 {
			t.Errorf("%s line %d is number %d: the lines count up from 1, one each", doorNumbers, i+1, l.number)
		}
	}
	last := lines[len(lines)-1]
	if last.digest != digest {
		t.Errorf("the pinned messages' digest is %s, and %s's last line, number %d, holds %s: a changed message takes a new line "+
			"(SKEIN_GOLDEN=write go test ./internal/kernel/spec adds it) and DoorVersion raised to its number", digest, doorNumbers, last.number, last.digest)
	}
	if DoorVersion != last.number {
		t.Errorf("DoorVersion is %d and %s's last line is number %d", DoorVersion, doorNumbers, last.number)
	}
}

// pinName is the file a message of m is pinned in: its method and path, as
// one word, and which side.
func pinName(m DoorMessage, side string) string {
	p := strings.NewReplacer("/", "-", "{", "", "}", "").Replace(strings.TrimPrefix(m.Path, "/"))
	return strings.ToLower(m.Method) + "-" + p + "." + side
}

func readPins(t *testing.T) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(doorPins)
	if err != nil {
		t.Fatalf("%s: %v", doorPins, err)
	}
	got := map[string]string{}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(doorPins, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		got[e.Name()] = string(b)
	}
	return got
}

// pinsDigest is the sha256 of the pinned files, each its name and its bytes,
// in the order of their names.
func pinsDigest(t *testing.T) string {
	t.Helper()
	pins := readPins(t)
	names := make([]string, 0, len(pins))
	for n := range pins {
		names = append(names, n)
	}
	slices.Sort(names)
	h := sha256.New()
	for _, n := range names {
		fmt.Fprintf(h, "%s\n%d\n%s", n, len(pins[n]), pins[n])
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

type numberLine struct {
	number int
	digest string
}

func numberLines(t *testing.T) []numberLine {
	t.Helper()
	f, err := os.Open(doorNumbers)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []numberLine
	s := bufio.NewScanner(f)
	for s.Scan() {
		n, d, ok := strings.Cut(s.Text(), " ")
		num, err := strconv.Atoi(n)
		if !ok || err != nil || !strings.HasPrefix(d, "sha256:") {
			t.Fatalf("%s holds %q: a line is a number and sha256:<hex>", doorNumbers, s.Text())
		}
		out = append(out, numberLine{num, d})
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// pathConstants is every constant of this package, outside its tests, whose
// name ends in Path and whose value is a path: the door's paths. The paths
// in databaseprogram.go are of another program's socket, skein-database's.
func pathConstants(t *testing.T) map[string]string {
	t.Helper()
	fset := token.NewFileSet()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") || name == "databaseprogram.go" {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.CONST {
				continue
			}
			for _, s := range g.Specs {
				v := s.(*ast.ValueSpec)
				for i, id := range v.Names {
					if !strings.HasSuffix(id.Name, "Path") || i >= len(v.Values) {
						continue
					}
					lit, ok := v.Values[i].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					if p, err := strconv.Unquote(lit.Value); err == nil && strings.HasPrefix(p, "/") {
						out[id.Name] = p
					}
				}
			}
		}
	}
	if len(out) == 0 {
		t.Fatal("no path of the door read from the package's files")
	}
	return out
}

// shapeOf is the JSON shape of v's type, one line a key: its dotted name and
// its Go type, with the tag's options; "none" for no body. It is what a
// message's pinned file holds.
func shapeOf(v any) string {
	if v == nil {
		return "none\n"
	}
	if l, ok := v.(DoorLines); ok {
		out := "lines, one JSON object each\n"
		if l.First != nil {
			out += "first:\n" + shapeOf(l.First)
		}
		return out + "each:\n" + shapeOf(l.Each)
	}
	t := reflect.TypeOf(v)
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", goType(t))
	shapeInto(&b, t, "", map[reflect.Type]bool{})
	return b.String()
}

// leaf is whether t is written as one JSON value of its own, not as fields.
func leaf(t reflect.Type) bool {
	if t == reflect.TypeFor[time.Time]() || t == reflect.TypeFor[json.RawMessage]() {
		return true
	}
	for _, m := range []reflect.Type{reflect.TypeFor[json.Marshaler](), reflect.TypeFor[encoding.TextMarshaler]()} {
		if t.Implements(m) || reflect.PointerTo(t).Implements(m) {
			return true
		}
	}
	switch t.Kind() {
	case reflect.Struct, reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
		return false
	}
	return true
}

func shapeInto(b *strings.Builder, t reflect.Type, prefix string, seen map[reflect.Type]bool) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if leaf(t) {
		return
	}
	switch t.Kind() {
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return // []byte is base64, one value
		}
		shapeInto(b, t.Elem(), prefix+"[]", seen)
		return
	case reflect.Map:
		shapeInto(b, t.Elem(), prefix+"{}", seen)
		return
	case reflect.Struct:
	default:
		return
	}
	if seen[t] {
		fmt.Fprintf(b, "%s ... %s again\n", prefix, t)
		return
	}
	seen[t] = true
	defer delete(seen, t)
	for f := range t.Fields() {
		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, opts, _ := strings.Cut(tag, ",")
		if f.Anonymous && name == "" {
			ft := f.Type
			for ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct && !leaf(ft) {
				shapeInto(b, ft, prefix, seen)
				continue
			}
		}
		if name == "" {
			name = f.Name
		}
		key := prefix + "." + name
		if prefix == "" {
			key = name
		}
		line := key + " " + goType(f.Type)
		if opts != "" {
			line += " " + opts
		}
		fmt.Fprintln(b, line)
		shapeInto(b, f.Type, key, seen)
	}
}

// goType is t as Go spells it, json.RawMessage by that name whatever the
// toolchain aliases it to.
func goType(t reflect.Type) string {
	return strings.ReplaceAll(t.String(), reflect.TypeFor[json.RawMessage]().String(), "json.RawMessage")
}
