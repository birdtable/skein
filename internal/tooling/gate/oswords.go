package main

import (
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// The scan for what a system alone knows: its folders, its programs, its environment names, its
// name, its file modes and separators, and a value of skein's own that stands for it. It is
// gragas's TestNoNewOsKnowledge (arch.ports.24) with programs, a system's name as a string and
// joined constants added, and its words are a data file, gate/os-words.txt, so the rule's owner can
// take the table over whole. It reads the syntax tree, tests included, never a line of text: a
// comment is no hit, and testdata is not walked.

// An osWord is a row of the table.
type osWord struct {
	id    string   // what a row of the list names
	kind  string   // path, program, environment, system, value or code
	word  string   // what is looked for
	match string   // how: one of osMatches, or a kind of code
	home  []string // the packages a value belongs to, where naming it is no hit
	why   string   // what it says of a system
	use   string   // the call that answers it instead
	re    *regexp.Regexp
}

// An osHit is one place a file names a word of the table.
type osHit struct {
	id, text string
	line     int
}

// osTable reads the table: "id | kind | word | match | home | why | instead" a line, # comments and
// blank lines left out. A row that is not whole, an id given twice and a match it does not know are
// errors, never a row passed over. In the merge base's table, base, a match this gate no longer
// knows is passed over: a match that comes to read more takes a new name, and its words are then
// new ones.
func osTable(text []byte, base bool) ([]osWord, error) {
	var out []osWord
	seen := map[string]bool{}
	for i, l := range strings.Split(string(text), "\n") {
		if l = strings.TrimSpace(l); l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		f := strings.Split(l, " | ")
		if len(f) != 7 || slices.Contains(f, "") {
			return nil, fmt.Errorf("line %d is not \"id | kind | word | match | home | why | instead\": %s", i+1, l)
		}
		w := osWord{id: f[0], kind: f[1], word: f[2], match: f[3], why: f[5], use: f[6]}
		if f[4] != "-" {
			w.home = strings.Split(f[4], ",")
		}
		if seen[w.id] {
			return nil, fmt.Errorf("line %d: the id %s is given twice", i+1, w.id)
		}
		seen[w.id] = true
		re, ok := osMatch(w.match, w.word)
		if !ok && base {
			continue
		}
		if !ok {
			return nil, fmt.Errorf("line %d: %s is no way to match", i+1, w.match)
		}
		w.re = re
		out = append(out, w)
	}
	return out, nil
}

// sameWord is whether a and b find the same.
func sameWord(a, b osWord) bool {
	return a.id == b.id && a.word == b.word && a.match == b.match && slices.Equal(a.home, b.home)
}

// The two matches read of the file itself.
const (
	matchFile  = "file"
	matchBuild = "build"
)

// osMatch is the pattern of a string that holds word as match says, nil for a match the syntax tree
// answers and not a string's text, and whether match is known.
//
//	rooted  the start of a rooted path: after anything but a letter, a digit, a dot, a hyphen or a
//	        slash, so the /etc of a URL, or of /etcetera, is none
//	first   the whole string or a command's first word, as spelled, with or without .exe
//	first-any  the same in any case
//	env     a variable's name whole, before an =, or as $NAME, ${NAME} or %NAME%
//	env-any the same in any case, as Windows reads its own
//	envs    the same for every variable the word starts
//	suffix  the end of the string, in any case
//	text    the word is a pattern of its own
//
// and of the file and its code, where a string says nothing:
//
//	file      the file's name matches the word
//	build     a tag of its //go:build line matches the word
//	import    it imports the word, or a package below it
//	selector  it names the word, a package's path and a name of it, bare too through a dot import
//	compared  it compares a path separator with a fixed one (separators)
//	name      it names the word
//	against   it compares the word, a package's path and a constant of it, with a fixed one (against)
//	answer    it reads a name that holds a comparison of a system's value (answers)
//	mode      it asks a file's mode for its bits
//	octal     it writes an octal number where no permission is asked for
//	home      a test sets the first of the row's two variables and not the second (homeAlone)
//	output    a Taskfile or a script builds a program under a name with no .exe (recipeHits)
//	slash     a test compares a path with one written with / (slashPath)
//	given     a test gives the variable a value of its own (given)
//	built     a test builds the program itself, by testkit.Build (startedByHand)
//	id        no hit of its own: the word is an id that a new test file may still be listed with
func osMatch(match, word string) (*regexp.Regexp, bool) {
	q := regexp.QuoteMeta(word)
	name, fold := q, ""
	switch match {
	case "rooted":
		return regexp.MustCompile(`(^|[^A-Za-z0-9_.\-/])` + q + `(/|$|[^A-Za-z0-9_.\-])`), true
	case "first":
		return regexp.MustCompile(`^` + q + `(\.exe)?($|\s)`), true
	case "first-any":
		return regexp.MustCompile(`(?i)^` + q + `(\.exe)?($|\s)`), true
	case "envs", "env-any":
		if match == "envs" {
			name = q + `[A-Z_]*`
		} else {
			fold = `(?i)`
		}
		fallthrough
	case "env":
		return regexp.MustCompile(fold + `^` + name + `($|=)|\$\{?` + name + `\b|%` + name + `%`), true
	case "suffix":
		return regexp.MustCompile(`(?i)` + q + `$`), true
	case "text":
		re, err := regexp.Compile(word)
		return re, err == nil
	case matchFile, matchBuild:
		return anchored(word)
	case "import", "selector", "compared", "name", "mode", "octal", "home", "slash", "output", "id", "given", "built", "against", matchAnswer:
		return nil, true
	}
	return nil, false
}

// anchored is word as a pattern a whole name matches.
func anchored(word string) (*regexp.Regexp, bool) {
	re, err := regexp.Compile(`^(?:` + word + `)$`)
	return re, err == nil
}

// texts is whether a row's pattern is asked of the strings a file holds.
func (w osWord) texts() bool { return w.re != nil && w.match != matchFile && w.match != matchBuild }

// osFile is a parsed file, with its path below the root.
type osFile struct {
	rel   string
	ast   *ast.File
	set   *token.FileSet
	tags  []string          // the tags of its //go:build line
	names map[string]string // the path of each package it imports, by the file's name for it
	bare  []string          // the path of each package whose names it takes bare, by a dot import
}

// parseOSFile is rel's source read as far as the scan needs.
func parseOSFile(rel string, src []byte) (osFile, error) {
	f := osFile{rel: rel, set: token.NewFileSet(), names: map[string]string{}}
	var err error
	if f.ast, err = parser.ParseFile(f.set, rel, src, 0); err != nil {
		return f, err
	}
	for l := range strings.Lines(string(src[:f.set.Position(f.ast.Package).Offset])) {
		if l = strings.TrimSpace(l); !constraint.IsGoBuild(l) {
			continue
		}
		x, err := constraint.Parse(l)
		if err != nil {
			return f, fmt.Errorf("%s: %w", rel, err)
		}
		x.Eval(func(tag string) bool { f.tags = append(f.tags, tag); return false })
	}
	for _, im := range f.ast.Imports {
		if p, err := strconv.Unquote(im.Path.Value); err == nil {
			switch {
			case im.Name == nil:
				f.names[strings.TrimPrefix(path.Base(p), "go-")] = p // go-testkit's package is testkit
			case im.Name.Name == ".":
				f.bare = append(f.bare, p)
			default:
				f.names[im.Name.Name] = p
			}
		}
	}
	return f, nil
}

// named is "path.Name" where e names a thing of a package the file imports, else "".
func (f osFile) named(e ast.Expr) string {
	if s, ok := e.(*ast.SelectorExpr); ok {
		if id, ok := s.X.(*ast.Ident); ok && id.Obj == nil && f.names[id.Name] != "" {
			return f.names[id.Name] + "." + s.Sel.Name
		}
	}
	return ""
}

// osScan is every hit of table in files, by file, a file with none left out. read gives a file's
// bytes. A file that does not parse is an error, never a pass.
func osScan(table []osWord, files []string, read func(string) ([]byte, error)) (map[string][]osHit, error) {
	parsed, hits := make([]osFile, len(files)), make([][]osHit, len(files))
	errs := make([]error, len(files))
	each(len(files), func(i int) {
		b, err := read(files[i])
		if err != nil {
			errs[i] = err
			return
		}
		if recipeFile(files[i]) {
			hits[i] = recipeHits(table, string(b))
			return
		}
		parsed[i], errs[i] = parseOSFile(files[i], b)
	})
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	pkgs := map[string]*osPackage{}
	for _, f := range parsed {
		if f.ast == nil {
			continue // a recipe, read already
		}
		p := pkgs[f.pkg()]
		if p == nil {
			p = &osPackage{consts: map[string]ast.Expr{}}
			pkgs[f.pkg()] = p
		}
		p.files = append(p.files, f)
		packageConsts(f.ast, p.consts)
	}
	all := slices.Collect(maps.Values(pkgs))
	each(len(all), func(i int) {
		all[i].seps = separators(all[i].files)
		all[i].answers = answers(table, all[i])
	})
	each(len(files), func(i int) {
		if parsed[i].ast == nil {
			return
		}
		r := &osReader{table: table, osFile: parsed[i], pkg: pkgs[parsed[i].pkg()], skip: map[ast.Node]bool{}, quiet: map[*ast.Ident]bool{}}
		hits[i] = r.read()
	})
	out := map[string][]osHit{}
	for i, h := range hits {
		if len(h) > 0 {
			out[files[i]] = h
		}
	}
	return out, nil
}

// An osPackage is what a file's reader knows of its package.
type osPackage struct {
	files   []osFile
	consts  map[string]ast.Expr // its constants, by name
	seps    *separatorSet
	answers *answerSet
}

// pkg is the package f is of: its folder and its name, since a folder may hold a package and its
// external test.
func (f osFile) pkg() string { return path.Dir(f.rel) + " " + f.ast.Name.Name }

// each runs do for 0 to n, as many at a time as the machine has processors.
func each(n int, do func(int)) {
	var wg sync.WaitGroup
	next := make(chan int)
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for i := range next {
				do(i)
			}
		})
	}
	for i := range n {
		next <- i
	}
	close(next)
	wg.Wait()
}

// packageConsts adds to into the constants file declares outside a function, each by its name.
func packageConsts(file *ast.File, into map[string]ast.Expr) {
	for _, d := range file.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, s := range g.Specs {
			if v, ok := s.(*ast.ValueSpec); ok {
				for i := range min(len(v.Names), len(v.Values)) {
					into[v.Names[i].Name] = v.Values[i]
				}
			}
		}
	}
}

// An osReader reads one file.
type osReader struct {
	osFile
	table []osWord
	pkg   *osPackage
	skip  map[ast.Node]bool   // nodes that count for nothing where they stand
	quiet map[*ast.Ident]bool // names that read no answer where they stand (answersIn)
	hits  []osHit
}

func (r *osReader) add(w osWord, n ast.Node, text string) {
	if slices.Contains(w.home, path.Dir(r.rel)) {
		return
	}
	r.hits = append(r.hits, osHit{w.id, text, r.set.Position(n.Pos()).Line})
}

// byMatch adds a hit at n for each row of the table matched as match whose word is word.
func (r *osReader) byMatch(match, word string, n ast.Node) {
	for _, w := range r.table {
		if w.match == match && w.word == word {
			r.add(w, n, word)
		}
	}
}

func (r *osReader) read() []osHit {
	for _, w := range r.table {
		if w.match == matchFile && w.re.MatchString(path.Base(r.rel)) {
			r.add(w, r.ast, path.Base(r.rel))
		}
		if w.match == matchBuild {
			for _, tag := range r.tags {
				if w.re.MatchString(tag) {
					r.add(w, r.ast, tag)
				}
			}
		}
	}
	r.imports()
	ast.Inspect(r.ast, r.node)
	return r.hits
}

// imports reads what the file imports, whose paths are then no strings of the program's.
func (r *osReader) imports() {
	for _, im := range r.ast.Imports {
		r.skip[im.Path] = true
		p, err := strconv.Unquote(im.Path.Value)
		if err != nil {
			continue
		}
		for _, w := range r.table {
			if w.match == "import" && (p == w.word || strings.HasPrefix(p, w.word+"/")) {
				r.add(w, im, p)
			}
		}
	}
}

// bareName reads x as a name of each package the file imports with a dot.
func (r *osReader) bareName(x *ast.Ident) {
	for _, p := range r.bare {
		if x.Obj == nil {
			r.byMatch("selector", p+"."+x.Name, x)
		}
	}
}

// node is ast.Inspect's visit: false where a joined string's parts need no second look.
func (r *osReader) node(n ast.Node) bool {
	if n == nil || r.skip[n] {
		return false
	}
	r.startedByHand(n)
	r.answersIn(n)
	switch x := n.(type) {
	case *ast.Field: // a tag is a name for a file's reader, not a string of the program's
		if x.Tag != nil {
			r.skip[x.Tag] = true
		}
	case *ast.Ident:
		r.byMatch("name", x.Name, x)
		r.bareName(x)
	case *ast.FuncDecl:
		r.homeAlone(x)
	case *ast.SelectorExpr:
		r.byMatch("selector", r.named(x), x)
	case *ast.CallExpr:
		if sel, ok := x.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Perm" && len(x.Args) == 0 && !r.permOf(sel.X) {
			r.byMatch("mode", "Mode", x) // a file's mode, asked at once or through a name it was given
		}
		if i, ok := r.permArg(x); ok {
			if lit, ok := x.Args[i].(*ast.BasicLit); ok && octalLiteral(lit) {
				r.skip[lit] = true // the permission a call is given
			}
		}
		r.slashCall(x)
	case *ast.SwitchStmt:
		r.separatorSwitch(x)
	case *ast.CaseClause:
		for _, e := range x.List {
			r.devNull(e)
		}
	case *ast.BinaryExpr:
		return r.binary(x)
	case *ast.BasicLit:
		if octalLiteral(x) {
			r.byMatch("octal", "0", x)
		}
		if s, ok := r.fold(x, nil); ok {
			r.text(s, x, nil)
		}
	}
	return true
}

// binary reads a comparison, a masked mode and a join. A join of constants is read once, whole, and
// a word one of the constants it names already holds is that constant's hit and not the join's.
func (r *osReader) binary(x *ast.BinaryExpr) bool {
	switch x.Op { //nolint:exhaustive // no other operator says anything of a system
	case token.EQL, token.NEQ:
		r.devNull(x.X)
		r.devNull(x.Y)
		r.compared(x.X, x.Y, x)
		r.compared(x.Y, x.X, x)
		r.against(x.X, x.Y, x)
		r.against(x.Y, x.X, x)
		r.slashPath(x.X, x.Y, x)
		r.slashPath(x.Y, x.X, x)
	case token.AND, token.AND_NOT:
		if modeCall(x.X) || modeCall(x.Y) {
			r.byMatch("mode", "Mode", x)
		}
	case token.ADD:
		var named []string
		if s, ok := r.fold(x, &named); ok {
			r.text(s, x, named)
			return false
		}
	}
	return true
}

// text adds a hit for each row whose word s holds, but one a string of but holds already.
func (r *osReader) text(s string, n ast.Node, but []string) {
	for _, w := range r.table {
		if w.texts() && w.re.MatchString(s) && !slices.ContainsFunc(but, w.re.MatchString) {
			r.add(w, n, s)
		}
	}
}

// devNull marks the literal "/dev/null" compared with a value or a case of a switch: text another
// program wrote (a shell's word, git's +++ line), as gragas reads it.
func (r *osReader) devNull(e ast.Expr) {
	if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
		if s, err := strconv.Unquote(lit.Value); err == nil && s == "/dev/null" {
			r.skip[lit] = true
		}
	}
}

// fold is the value of a constant string: a literal, a constant the file or its package declares, a
// parenthesised one, or a + of such. The value of each constant it goes through is added to named.
// A constant of another package is not followed.
func (r *osReader) fold(e ast.Expr, named *[]string) (string, bool) {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(x.Value)
		return s, err == nil
	case *ast.ParenExpr:
		return r.fold(x.X, named)
	case *ast.BinaryExpr:
		if x.Op != token.ADD {
			return "", false
		}
		a, ok := r.fold(x.X, named)
		if !ok {
			return "", false
		}
		b, ok := r.fold(x.Y, named)
		return a + b, ok
	case *ast.Ident:
		v := r.constant(x)
		if v == nil {
			return "", false
		}
		s, ok := r.fold(v, nil)
		if ok && named != nil {
			*named = append(*named, s)
		}
		return s, ok
	}
	return "", false
}

// constant is what the constant id names is declared as, nil where id is no constant of the file's
// or its package's: a variable, or a name a function declares over the package's.
func (r *osReader) constant(id *ast.Ident) ast.Expr {
	if id.Obj == nil {
		return r.pkg.consts[id.Name]
	}
	v, ok := id.Obj.Decl.(*ast.ValueSpec)
	if !ok || id.Obj.Kind != ast.Con {
		return nil
	}
	for i, n := range v.Names {
		if n.Name == id.Name && i < len(v.Values) {
			return v.Values[i]
		}
	}
	return nil
}

// octalLiteral is whether an integer is written in octal, 0o755 or 0755: a file's mode.
func octalLiteral(x *ast.BasicLit) bool {
	v := x.Value
	if x.Kind != token.INT {
		return false
	}
	if strings.HasPrefix(v, "0o") || strings.HasPrefix(v, "0O") {
		return true
	}
	return len(v) > 1 && v[0] == '0' && strings.Trim(v[1:], "01234567_") == ""
}

// modeCall is whether e calls a method named Mode with no argument.
func modeCall(e ast.Expr) bool {
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Mode" && len(call.Args) == 0
}

// permOf is whether e makes a mode of a number, os.FileMode(n): one the code holds, not a file's.
func (r *osReader) permOf(e ast.Expr) bool {
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	name := r.named(call.Fun)
	return name == "os.FileMode" || name == "io/fs.FileMode"
}

// permAt is where a call takes its permission: the index of the argument, of a call of so many.
type permAt struct{ arg, of int }

// permFuncs is the functions and conversions that take a permission, by import path and name. A
// call of anything else, a helper of skein's included, gives its octal no pass.
func permFuncs(name string) (permAt, bool) {
	at, ok := map[string]permAt{
		"os.Chmod": {1, 2}, "os.Mkdir": {1, 2}, "os.MkdirAll": {1, 2}, "os.WriteFile": {2, 3}, "os.OpenFile": {2, 3},
		"os.FileMode": {0, 1}, "io/fs.FileMode": {0, 1},
		"github.com/birdtable/go-files/write.Mode": {0, 1}, "github.com/birdtable/go-files/write.LogMode": {0, 1},
		"github.com/birdtable/go-files/confine.Mkdir": {2, 3}, "github.com/birdtable/go-files/confine.Open": {3, 4},
		"github.com/birdtable/go-files/trust/trusttest.Perm": {2, 3},
		"github.com/birdtable/go-socket/listen.SocketMode":   {0, 1},
	}[name]
	return at, ok
}

// permMethods is the methods that take a permission, of *os.File, *os.Root and *zip.FileHeader,
// read by name and count of arguments: a receiver's type is not on the syntax tree.
func permMethods(name string) []permAt {
	return map[string][]permAt{
		"Chmod": {{0, 1}, {1, 2}}, "Mkdir": {{1, 2}}, "MkdirAll": {{1, 2}},
		"WriteFile": {{2, 3}}, "OpenFile": {{2, 3}}, "SetMode": {{0, 1}},
	}[name]
}

// permArg is the argument where call takes a permission, and whether it takes one there.
func (r *osReader) permArg(call *ast.CallExpr) (int, bool) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return 0, false
	}
	if name := r.named(sel); name != "" {
		at, ok := permFuncs(name)
		return at.arg, ok && at.of == len(call.Args)
	}
	for _, at := range permMethods(sel.Sel.Name) {
		if at.of == len(call.Args) {
			return at.arg, true
		}
	}
	return 0, false
}
