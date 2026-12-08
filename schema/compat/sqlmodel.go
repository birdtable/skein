package compat

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// sqlmodel.go reads a DDL file as a small model: its tables, each with its
// columns, key, constraints and options, its indexes and its views, each
// with the columns it returns. It reads tokens, never lines, so where a
// statement breaks its lines, how it spaces its words and the case of a
// keyword say nothing, and a comment is not read at all. What it does not
// know it refuses, named, rather than pass over: an unread statement is a
// change unseen.

// A Dialect is the SQL a DDL file is written in, which decides how a name
// is read: SQLite's names are the same in any case, quoted or not, and
// PostgreSQL folds an unquoted name to lower case and keeps a quoted one
// as written.
type Dialect string

const (
	// SQLite is the embedded store's dialect.
	SQLite Dialect = "sqlite"
	// PostgreSQL is a shared store's dialect.
	PostgreSQL Dialect = "postgresql"
)

type tokKind int

const (
	tWord   tokKind = iota // a keyword or an unquoted name
	tQuoted                // a quoted name
	tString                // a string literal, quotes and all
	tNumber
	tPunct
)

type token struct {
	kind tokKind
	text string // a quoted name's text is its name, unquoted
}

// operators are the punctuation read as one token, longest first.
var operators = []string{"->>", "->", "::", "<=", ">=", "<>", "!=", "==", "||", "<<", ">>"} //nolint:gochecknoglobals // a fixed list, read only

// tokens is src as d's tokens, comments left out.
func tokens(d Dialect, src string) ([]token, error) {
	var out []token
	for i := 0; i < len(src); {
		next, err := skip(src, i)
		if err != nil {
			return nil, err
		}
		if next > i {
			i = next
			continue
		}
		t, end, err := lex(d, src, i)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
		i = end
	}
	return out, nil
}

// skip is the end of the space or the comment at i, i where none is.
func skip(src string, i int) (int, error) {
	switch {
	case strings.IndexByte(" \t\n\r\f", src[i]) >= 0:
		return i + 1, nil
	case strings.HasPrefix(src[i:], "--"):
		if j := strings.IndexByte(src[i:], '\n'); j >= 0 {
			return i + j, nil
		}
		return len(src), nil
	case strings.HasPrefix(src[i:], "/*"):
		j := strings.Index(src[i+2:], "*/")
		if j < 0 {
			return 0, fmt.Errorf("a comment at byte %d is never closed", i)
		}
		return i + j + 4, nil
	}
	return i, nil
}

// lex is the token at i and where it ends.
func lex(d Dialect, src string, i int) (token, int, error) {
	c := src[i]
	switch {
	case c == '\'':
		end, ok := closing(src, i, '\'')
		if !ok {
			return token{}, 0, fmt.Errorf("a string at byte %d is never closed", i)
		}
		return token{tString, src[i:end]}, end, nil
	case c == '"' || (d == SQLite && (c == '`' || c == '[')):
		return quotedName(src, i)
	case c == '$' && d == PostgreSQL:
		if tag := dollarTag(src, i); tag != "" {
			j := strings.Index(src[i+len(tag):], tag)
			if j < 0 {
				return token{}, 0, fmt.Errorf("a dollar-quoted string at byte %d is never closed", i)
			}
			end := i + len(tag) + j + len(tag)
			return token{tString, src[i:end]}, end, nil
		}
	case isWordByte(c) && !isDigit(c):
		j := i
		for j < len(src) && (isWordByte(src[j]) || src[j] == '$') {
			j++
		}
		return token{tWord, src[i:j]}, j, nil
	case isDigit(c) || (c == '.' && i+1 < len(src) && isDigit(src[i+1])):
		j := numberEnd(src, i)
		return token{tNumber, strings.ToLower(src[i:j])}, j, nil
	}
	for _, o := range operators {
		if strings.HasPrefix(src[i:], o) {
			return token{tPunct, o}, i + len(o), nil
		}
	}
	return token{tPunct, string(c)}, i + 1, nil
}

// dollarTag is the tag of PostgreSQL's dollar-quoted string that starts at
// i, $$ or $name$, "" where none does.
func dollarTag(src string, i int) string {
	for j := i + 1; j < len(src); j++ {
		switch c := src[j]; {
		case c == '$':
			return src[i : j+1]
		case !isWordByte(c) || (j == i+1 && isDigit(c)):
			return ""
		}
	}
	return ""
}

// numberEnd is the end of the number at i: digits, a point, letters and
// the sign of an exponent.
func numberEnd(src string, i int) int {
	j := i
	for j < len(src) && (isWordByte(src[j]) || src[j] == '.' || (strings.IndexByte("+-", src[j]) >= 0 && src[j-1]|0x20 == 'e')) {
		j++
	}
	return j
}

// quotedName is the name quoted at i: in "", or in SQLite also in backticks or
// [], a doubled quote inside it being one.
func quotedName(src string, i int) (token, int, error) {
	q := src[i]
	if q == '[' {
		q = ']'
	}
	end, ok := closing(src, i, q)
	if !ok {
		return token{}, 0, fmt.Errorf("a quoted name at byte %d is never closed", i)
	}
	name := src[i+1 : end-1]
	if q != ']' {
		name = strings.ReplaceAll(name, string(q)+string(q), string(q))
	}
	return token{tQuoted, name}, end, nil
}

// closing is the end of the quoted run that opens at i and closes at q, a
// doubled q inside it being one q.
func closing(src string, i int, q byte) (int, bool) {
	for j := i + 1; j < len(src); j++ {
		if src[j] != q {
			continue
		}
		if q != ']' && j+1 < len(src) && src[j+1] == q {
			j++
			continue
		}
		return j + 1, true
	}
	return 0, false
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isWordByte(c byte) bool {
	return c == '_' || isDigit(c) || (c|0x20 >= 'a' && c|0x20 <= 'z') || c >= 0x80
}

// is is whether t is the keyword w, in any case.
func (t token) is(w string) bool { return t.kind == tWord && strings.EqualFold(t.text, w) }

// A sqlModel is what one DDL file declares, by name.
type sqlModel struct {
	tables  map[string]*sqlTable
	indexes map[string]sqlIndex
	views   map[string]sqlView
}

type sqlTable struct {
	columns     []sqlColumn
	key         []string
	constraints []string // the table's own: unique, check and foreign key, canonical
	options     []string // after its closing bracket: strict, without rowid
}

type sqlColumn struct {
	name, typ string
	notNull   bool
	dflt      string // canonical, "" for none
	check     string // canonical, each CHECK of the column joined with and
	generated string // an identity or a generated column's clause, canonical
	collate   string
}

type sqlIndex struct {
	table   string
	unique  bool
	entries []string // each column or expression, canonical
	rest    string   // what follows the entries: a WHERE, an INCLUDE
}

type sqlView struct {
	columns []string
	body    string // the SELECT, canonical
}

// readSQL is src's model, read as d writes it.
func readSQL(d Dialect, src string) (*sqlModel, error) {
	if d != SQLite && d != PostgreSQL {
		return nil, fmt.Errorf("the dialect %q is neither %q nor %q", d, SQLite, PostgreSQL)
	}
	toks, err := tokens(d, src)
	if err != nil {
		return nil, err
	}
	m := &sqlModel{tables: map[string]*sqlTable{}, indexes: map[string]sqlIndex{}, views: map[string]sqlView{}}
	n := 0
	for _, st := range statements(toks) {
		n++
		p := &stmt{d: d, toks: st}
		if err := p.read(m); err != nil {
			return nil, fmt.Errorf("statement %d (%s): %w", n, canon(d, st[:min(len(st), 4)]), err)
		}
	}
	for name, t := range m.tables {
		if len(t.columns) == 0 {
			return nil, fmt.Errorf("table %s has no column", name)
		}
	}
	return m, nil
}

// statements are toks split at each semicolon outside brackets, none
// empty.
func statements(toks []token) [][]token {
	var out [][]token
	depth, start := 0, 0
	for i, t := range toks {
		switch {
		case t.kind != tPunct:
		case t.text == "(":
			depth++
		case t.text == ")":
			depth--
		case t.text == ";" && depth == 0:
			if i > start {
				out = append(out, toks[start:i])
			}
			start = i + 1
		}
	}
	if start < len(toks) {
		out = append(out, toks[start:])
	}
	return out
}

// stmt reads one statement's tokens in turn.
type stmt struct {
	d    Dialect
	toks []token
	i    int
}

func (p *stmt) peek() token {
	if p.i < len(p.toks) {
		return p.toks[p.i]
	}
	return token{tPunct, ""}
}

func (p *stmt) at(w string) bool { return p.peek().is(w) }

// eat takes the words ws if they come next, in order.
func (p *stmt) eat(ws ...string) bool {
	for k, w := range ws {
		if p.i+k >= len(p.toks) || !p.toks[p.i+k].is(w) {
			return false
		}
	}
	p.i += len(ws)
	return true
}

func (p *stmt) want(ws ...string) error {
	if !p.eat(ws...) {
		return fmt.Errorf("%q where %s comes", canon(p.d, p.toks[p.i:min(len(p.toks), p.i+3)]), strings.ToUpper(strings.Join(ws, " ")))
	}
	return nil
}

func (p *stmt) punct(s string) bool {
	if t := p.peek(); t.kind == tPunct && t.text == s {
		p.i++
		return true
	}
	return false
}

func (p *stmt) done() bool { return p.i >= len(p.toks) }

// name is the name that comes next, dotted parts and all, as d reads it.
func (p *stmt) name() (string, error) {
	var parts []string
	for {
		t := p.peek()
		if t.kind != tWord && t.kind != tQuoted {
			return "", fmt.Errorf("%q where a name comes", t.text)
		}
		p.i++
		parts = append(parts, nameOf(p.d, t))
		if !p.punct(".") {
			return strings.Join(parts, "."), nil
		}
	}
}

func nameOf(d Dialect, t token) string {
	if t.kind == tWord || d == SQLite {
		return strings.ToLower(t.text)
	}
	return t.text
}

// group is the bracketed run that comes next, without its brackets.
func (p *stmt) group() ([]token, error) {
	if !p.punct("(") {
		return nil, fmt.Errorf("%q where ( comes", p.peek().text)
	}
	start, depth := p.i, 1
	for ; p.i < len(p.toks); p.i++ {
		switch t := p.toks[p.i]; {
		case t.kind != tPunct:
		case t.text == "(":
			depth++
		case t.text == ")":
			if depth--; depth == 0 {
				p.i++
				return p.toks[start : p.i-1], nil
			}
		}
	}
	return nil, fmt.Errorf("a ( is never closed")
}

// names is a bracketed list of names: a key's, an index's or a view's.
func (p *stmt) names() ([]string, error) {
	g, err := p.group()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, part := range split(g) {
		if len(part) == 0 || (part[0].kind != tWord && part[0].kind != tQuoted) {
			return nil, fmt.Errorf("(%s) is not a list of names", canon(p.d, g))
		}
		out = append(out, nameOf(p.d, part[0]))
	}
	return out, nil
}

// split is toks cut at each comma outside brackets.
func split(toks []token) [][]token {
	var out [][]token
	depth, start := 0, 0
	for i, t := range toks {
		switch {
		case t.kind != tPunct:
		case t.text == "(":
			depth++
		case t.text == ")":
			depth--
		case t.text == "," && depth == 0:
			out = append(out, toks[start:i])
			start = i + 1
		}
	}
	return append(out, toks[start:])
}

// canon is toks as one text the same for every spacing and case of them:
// words in lower case, a quoted name bare where it can be, a space between
// tokens but inside brackets and around a dot or a comma.
func canon(d Dialect, toks []token) string {
	var b strings.Builder
	for i, t := range toks {
		if i > 0 && !closes(t) && !opens(toks[i-1]) {
			b.WriteByte(' ')
		}
		switch t.kind {
		case tWord:
			b.WriteString(strings.ToLower(t.text))
		case tQuoted:
			b.WriteString(quoteName(nameOf(d, t)))
		default:
			b.WriteString(t.text)
		}
	}
	return b.String()
}

// closes is whether t takes no space before it: ), a comma or a dot.
func closes(t token) bool {
	return t.kind == tPunct && strings.Contains("),.", t.text) && len(t.text) == 1
}

// opens is whether t takes no space after it: ( or a dot.
func opens(t token) bool { return t.kind == tPunct && (t.text == "(" || t.text == ".") }

// quoteName is a name bare when it is lower-case letters, digits and _,
// quoted otherwise.
func quoteName(n string) string {
	for i := range len(n) {
		if c := n[i]; c != '_' && (c < 'a' || c > 'z') && (i == 0 || !isDigit(c)) {
			return `"` + strings.ReplaceAll(n, `"`, `""`) + `"`
		}
	}
	return n
}

// read reads one statement into m.
func (p *stmt) read(m *sqlModel) error {
	switch {
	case p.eat("create"):
		p.eat("or", "replace")
		_ = p.eat("temporary") || p.eat("temp") || p.eat("unlogged")
		switch {
		case p.eat("table"):
			return p.table(m)
		case p.eat("unique", "index"):
			return p.index(m, true)
		case p.eat("index"):
			return p.index(m, false)
		case p.eat("view"):
			return p.view(m)
		}
	case p.eat("alter", "table"):
		return p.alter(m)
	case p.d == PostgreSQL && p.eat("do"):
		return p.do(m)
	}
	return fmt.Errorf("a statement it does not read: only CREATE TABLE, CREATE INDEX, CREATE VIEW, ALTER TABLE ADD and a DO block guarding one are read")
}

// do reads a PostgreSQL DO block as the one statement it guards, the form
// a key added only where it is missing takes:
// BEGIN IF NOT EXISTS (...) THEN <statement>; END IF; END.
func (p *stmt) do(m *sqlModel) error {
	t := p.peek()
	tag := ""
	if t.kind == tString {
		tag = dollarTag(t.text, 0)
	}
	if tag == "" {
		return errors.New("a DO block that is not dollar-quoted")
	}
	toks, err := tokens(p.d, strings.TrimSuffix(strings.TrimPrefix(t.text, tag), tag))
	if err != nil {
		return err
	}
	body := statements(toks)
	guard := &stmt{d: p.d, toks: append([]token(nil), body[0]...)}
	if len(body) != 3 || !guard.eat("begin", "if", "not", "exists") || !guard.punct("(") {
		return errors.New("a DO block it does not read: only BEGIN IF NOT EXISTS (...) THEN <statement>; END IF; END is read")
	}
	for depth := 1; depth > 0 && guard.i < len(guard.toks); guard.i++ {
		switch tk := guard.toks[guard.i]; {
		case tk.kind == tPunct && tk.text == "(":
			depth++
		case tk.kind == tPunct && tk.text == ")":
			depth--
		}
	}
	end := &stmt{d: p.d, toks: body[1]}
	last := &stmt{d: p.d, toks: body[2]}
	if !guard.eat("then") || !end.eat("end", "if") || end.i != len(end.toks) || !last.eat("end") || last.i != len(last.toks) {
		return errors.New("a DO block it does not read: only BEGIN IF NOT EXISTS (...) THEN <statement>; END IF; END is read")
	}
	inner := &stmt{d: p.d, toks: guard.toks[guard.i:]}
	return inner.read(m)
}

func (p *stmt) table(m *sqlModel) error {
	p.eat("if", "not", "exists")
	name, err := p.name()
	if err != nil {
		return err
	}
	if _, ok := m.tables[name]; ok {
		return fmt.Errorf("table %s is created twice", name)
	}
	if p.at("as") {
		return fmt.Errorf("table %s is made from a SELECT, which says no column", name)
	}
	body, err := p.group()
	if err != nil {
		return err
	}
	t := &sqlTable{}
	for _, item := range split(body) {
		q := &stmt{d: p.d, toks: item}
		if err := q.item(t); err != nil {
			return fmt.Errorf("table %s: %w", name, err)
		}
	}
	if !p.done() {
		for _, o := range split(p.toks[p.i:]) {
			t.options = append(t.options, canon(p.d, o))
		}
		slices.Sort(t.options)
	}
	m.tables[name] = t
	return nil
}

// constraintWords open a table's constraint, where a column's name would.
var constraintWords = []string{"constraint", "primary", "unique", "check", "foreign", "exclude"} //nolint:gochecknoglobals // a fixed list, read only

// item reads one line of a CREATE TABLE: a column, or a constraint.
func (p *stmt) item(t *sqlTable) error {
	if slices.ContainsFunc(constraintWords, p.at) {
		return p.constraint(t)
	}
	return p.column(t)
}

func (p *stmt) constraint(t *sqlTable) error {
	if p.eat("constraint") {
		if _, err := p.name(); err != nil {
			return err
		}
	}
	switch {
	case p.eat("primary", "key"):
		cols, err := p.names()
		if err != nil {
			return err
		}
		if t.key != nil {
			return fmt.Errorf("a second primary key, (%s)", strings.Join(cols, ", "))
		}
		t.key = cols
		return p.rest("the primary key")
	case p.eat("unique"):
		cols, err := p.names()
		if err != nil {
			return err
		}
		t.constraints = append(t.constraints, "unique ("+strings.Join(cols, ", ")+")")
		return p.rest("a unique constraint")
	case p.eat("check"):
		g, err := p.group()
		if err != nil {
			return err
		}
		t.constraints = append(t.constraints, "check ("+canon(p.d, g)+")")
		return p.rest("a check")
	case p.eat("foreign", "key"):
		cols, err := p.names()
		if err != nil {
			return err
		}
		ref, err := p.references()
		if err != nil {
			return err
		}
		t.constraints = append(t.constraints, "foreign key ("+strings.Join(cols, ", ")+") "+ref)
		return p.rest("a foreign key")
	}
	return fmt.Errorf("a constraint it does not read: %s", canon(p.d, p.toks[p.i:]))
}

// rest refuses what is left of a statement it has read to the end of.
func (p *stmt) rest(what string) error {
	if !p.done() {
		return fmt.Errorf("%s is followed by %q, which it does not read", what, canon(p.d, p.toks[p.i:]))
	}
	return nil
}

// references reads REFERENCES t (cols) and what follows it to the end of
// the key: its actions, its match and when it is checked.
func (p *stmt) references() (string, error) {
	if err := p.want("references"); err != nil {
		return "", err
	}
	ref, err := p.name()
	if err != nil {
		return "", err
	}
	out := "references " + ref
	if p.peek().text == "(" && p.peek().kind == tPunct {
		cols, err := p.names()
		if err != nil {
			return "", err
		}
		out += " (" + strings.Join(cols, ", ") + ")"
	}
	start := p.i
	for !p.done() {
		switch {
		case p.eat("on", "delete"), p.eat("on", "update"):
			_ = p.eat("set", "null") || p.eat("set", "default") || p.eat("no", "action") || p.eat("cascade") || p.eat("restrict")
		case p.eat("match"), p.eat("initially"):
			p.i++
		case p.eat("deferrable"), p.eat("not", "deferrable"):
		default:
			return out + tail(p.d, p.toks[start:p.i]), nil
		}
	}
	return out + tail(p.d, p.toks[start:p.i]), nil
}

func tail(d Dialect, toks []token) string {
	if len(toks) == 0 {
		return ""
	}
	return " " + canon(d, toks)
}

// columnWords end a column's type: each opens one of its constraints.
var columnWords = []string{"constraint", "primary", "not", "null", "unique", "check", "default", "references", "collate", "generated", "as"} //nolint:gochecknoglobals // a fixed list, read only

func (p *stmt) column(t *sqlTable) error {
	name, err := p.name()
	if err != nil {
		return err
	}
	if slices.ContainsFunc(t.columns, func(c sqlColumn) bool { return c.name == name }) {
		return fmt.Errorf("column %s is declared twice", name)
	}
	c := sqlColumn{name: name}
	start := p.i
	for !p.done() && !slices.ContainsFunc(columnWords, p.at) {
		if p.punct("(") {
			p.i--
			if _, err := p.group(); err != nil {
				return err
			}
			continue
		}
		p.i++
	}
	c.typ = typeName(p.d, p.toks[start:p.i])
	var checks []string
	for !p.done() {
		if err := p.columnConstraint(t, &c, &checks); err != nil {
			return fmt.Errorf("column %s: %w", name, err)
		}
	}
	c.check = strings.Join(checks, " and ")
	t.columns = append(t.columns, c)
	return nil
}

func (p *stmt) columnConstraint(t *sqlTable, c *sqlColumn, checks *[]string) error {
	switch {
	case p.eat("constraint"):
		_, err := p.name()
		return err
	case p.eat("not", "null"):
		c.notNull = true
	case p.eat("null"):
	case p.eat("primary", "key"):
		if t.key != nil {
			return fmt.Errorf("a second primary key")
		}
		t.key = []string{c.name}
		_ = p.eat("asc") || p.eat("desc")
		if p.eat("autoincrement") {
			c.generated = "autoincrement"
		}
	case p.eat("unique"):
		t.constraints = append(t.constraints, "unique ("+c.name+")")
	case p.eat("check"):
		g, err := p.group()
		if err != nil {
			return err
		}
		*checks = append(*checks, canon(p.d, g))
	case p.eat("default"):
		return p.dflt(c)
	case p.at("references"):
		ref, err := p.references()
		if err != nil {
			return err
		}
		t.constraints = append(t.constraints, "foreign key ("+c.name+") "+ref)
	case p.eat("collate"):
		n, err := p.name()
		c.collate = n
		return err
	case p.at("generated"), p.at("as"):
		return p.generated(c)
	default:
		return fmt.Errorf("%q, which it does not read", canon(p.d, p.toks[p.i:]))
	}
	return nil
}

// dflt reads a DEFAULT's value: a bracketed expression, a signed number or
// one token, and a PostgreSQL cast after it.
func (p *stmt) dflt(c *sqlColumn) error {
	start := p.i
	switch t := p.peek(); {
	case t.kind == tPunct && t.text == "(":
		if _, err := p.group(); err != nil {
			return err
		}
	case t.kind == tPunct && (t.text == "-" || t.text == "+"):
		p.i += 2
	case p.done() || t.kind == tPunct:
		return fmt.Errorf("a DEFAULT with no value")
	default:
		p.i++
	}
	for p.punct("::") {
		for !p.done() && p.peek().kind == tWord && !slices.ContainsFunc(columnWords, p.at) {
			p.i++
		}
	}
	c.dflt = canon(p.d, p.toks[start:min(p.i, len(p.toks))])
	return nil
}

// generated reads GENERATED ... AS IDENTITY, or a column computed AS
// (expr), STORED or VIRTUAL.
func (p *stmt) generated(c *sqlColumn) error {
	start := p.i
	if p.eat("generated") {
		if !p.eat("always") && !p.eat("by", "default") {
			return fmt.Errorf("GENERATED is neither ALWAYS nor BY DEFAULT")
		}
	}
	if err := p.want("as"); err != nil {
		return err
	}
	if p.eat("identity") {
		if p.peek().kind == tPunct && p.peek().text == "(" {
			if _, err := p.group(); err != nil {
				return err
			}
		}
	} else {
		if _, err := p.group(); err != nil {
			return err
		}
		_ = p.eat("stored") || p.eat("virtual")
	}
	c.generated = canon(p.d, p.toks[start:p.i])
	return nil
}

// pgTypes are PostgreSQL's other names for a type, each as the type's own
// name: int8 is bigint. SQLite has none, since there the words of a type
// decide its affinity and an INTEGER key is the row's id where an INT one
// is not.
var pgTypes = map[string]string{ //nolint:gochecknoglobals // a fixed set, read only
	"INT8": "BIGINT", "INT": sqlInteger, "INT4": sqlInteger, "INT2": "SMALLINT", "FLOAT8": "DOUBLE PRECISION",
	"FLOAT4": "REAL", "BOOL": "BOOLEAN", "DECIMAL": "NUMERIC", "VARCHAR": "CHARACTER VARYING",
	"TIMESTAMPTZ": "TIMESTAMP WITH TIME ZONE", "TIMETZ": "TIME WITH TIME ZONE",
}

// typeName is a column's type in capitals, one space between its words,
// and in PostgreSQL by its own name.
func typeName(d Dialect, toks []token) string {
	s := strings.ToUpper(canon(d, toks))
	if d == PostgreSQL {
		head, rest, _ := strings.Cut(s, " ")
		if h, paren, ok := strings.Cut(head, "("); ok {
			head, rest = h, "("+paren+strings.TrimPrefix(" "+rest, " ")
		}
		if full, ok := pgTypes[head]; ok {
			s = strings.TrimSpace(full + " " + rest)
		}
	}
	return s
}

func (p *stmt) index(m *sqlModel, unique bool) error {
	p.eat("concurrently")
	p.eat("if", "not", "exists")
	name, err := p.name()
	if err != nil {
		return err
	}
	if _, ok := m.indexes[name]; ok {
		return fmt.Errorf("index %s is created twice", name)
	}
	if err := p.want("on"); err != nil {
		return err
	}
	p.eat("only")
	ix := sqlIndex{unique: unique}
	if ix.table, err = p.name(); err != nil {
		return err
	}
	if p.eat("using") {
		p.i++
	}
	g, err := p.group()
	if err != nil {
		return err
	}
	for _, e := range split(g) {
		ix.entries = append(ix.entries, canon(p.d, e))
	}
	ix.rest = canon(p.d, p.toks[p.i:])
	m.indexes[name] = ix
	return nil
}

func (p *stmt) alter(m *sqlModel) error {
	p.eat("only")
	p.eat("if", "exists")
	name, err := p.name()
	if err != nil {
		return err
	}
	t, ok := m.tables[name]
	if !ok {
		return fmt.Errorf("table %s is altered before it is created", name)
	}
	if err := p.want("add"); err != nil {
		return err
	}
	if slices.ContainsFunc(constraintWords, p.at) {
		return p.constraint(t)
	}
	p.eat("column")
	return p.column(t)
}

func (p *stmt) view(m *sqlModel) error {
	p.eat("if", "not", "exists")
	name, err := p.name()
	if err != nil {
		return err
	}
	if _, ok := m.views[name]; ok {
		return fmt.Errorf("view %s is created twice", name)
	}
	var v sqlView
	if p.peek().kind == tPunct && p.peek().text == "(" {
		if v.columns, err = p.names(); err != nil {
			return err
		}
	}
	if err := p.want("as"); err != nil {
		return err
	}
	body := p.toks[p.i:]
	if v.columns == nil {
		if v.columns, err = selected(p.d, body); err != nil {
			return fmt.Errorf("view %s: %w", name, err)
		}
	}
	v.body = canon(p.d, body)
	m.views[name] = v
	return nil
}

// selectEnds end a SELECT's list of columns, outside brackets.
var selectEnds = []string{"from", "where", "group", "having", "window", "order", "limit", "offset", "union", "intersect", "except", "fetch"} //nolint:gochecknoglobals // a fixed list, read only

// notAlias are the words before a column's last word that make that word
// part of its expression, not its name: x IS NULL, CASE ... ELSE y.
var notAlias = []string{"is", "not", "and", "or", "like", "glob", "ilike", "in", "between", "collate", "case", "when", "then", "else", "escape", "distinct", "all", "end", "null"} //nolint:gochecknoglobals // a fixed list, read only

// selected are the names of the columns a view's SELECT returns, in order:
// those of its first SELECT, after any WITH. A column is named by its AS,
// a name after its expression, or the column it is; one with none is named
// by its expression, as SQLite names it.
func selected(d Dialect, body []token) ([]string, error) {
	p := &stmt{d: d, toks: body}
	if err := p.with(); err != nil {
		return nil, err
	}
	if err := p.want("select"); err != nil {
		return nil, err
	}
	if p.eat("distinct", "on") {
		if _, err := p.group(); err != nil {
			return nil, err
		}
	}
	_ = p.eat("distinct") || p.eat("all")
	var out []string
	for _, col := range split(p.list()) {
		if len(col) == 0 {
			return nil, fmt.Errorf("a SELECT with an empty column")
		}
		out = append(out, columnName(d, col))
	}
	return out, nil
}

// with passes over a WITH and each query it names, where one comes.
func (p *stmt) with() error {
	if !p.eat("with") {
		return nil
	}
	p.eat("recursive")
	for {
		if _, err := p.name(); err != nil {
			return err
		}
		if p.peek().kind == tPunct && p.peek().text == "(" {
			if _, err := p.group(); err != nil {
				return err
			}
		}
		if err := p.want("as"); err != nil {
			return err
		}
		_ = p.eat("materialized") || p.eat("not", "materialized")
		if _, err := p.group(); err != nil {
			return err
		}
		if !p.punct(",") {
			return nil
		}
	}
}

// list is a SELECT's columns: its tokens to the first word that ends them
// outside brackets.
func (p *stmt) list() []token {
	start, depth := p.i, 0
	for ; p.i < len(p.toks); p.i++ {
		t := p.toks[p.i]
		if depth == 0 && slices.ContainsFunc(selectEnds, t.is) {
			break
		}
		if t.kind == tPunct && t.text == "(" {
			depth++
		} else if t.kind == tPunct && t.text == ")" {
			depth--
		}
	}
	return p.toks[start:p.i]
}

// columnName is the name one column of a SELECT returns under.
func columnName(d Dialect, col []token) string {
	n := len(col)
	last := col[n-1]
	isName := last.kind == tQuoted || (last.kind == tWord && !slices.ContainsFunc(notAlias, last.is))
	if n == 1 {
		if isName {
			return nameOf(d, last)
		}
		return canon(d, col)
	}
	prev := col[n-2]
	// An alias follows an expression's end: a name, a literal or ). After
	// an operator, a dot or a word such as IS the last word is the
	// expression's own, but after the dot of t.c, which names c.
	afterExpr := (prev.kind != tPunct || prev.text == ")") && (prev.kind != tWord || !slices.ContainsFunc(notAlias, prev.is))
	switch {
	case prev.is("as") && (last.kind == tWord || last.kind == tQuoted):
		return nameOf(d, last)
	case n == 3 && col[1].kind == tPunct && col[1].text == "." && isName:
		return nameOf(d, last)
	case isName && afterExpr:
		return nameOf(d, last)
	}
	return canon(d, col)
}
