package record

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// A View is one of the schema's views (12.3): its name, its SQL in the
// subset (lint.go), the tables it reads and the columns it returns. A
// view's SQL is a SELECT; the table or the view each read names is
// registered before it.
type View struct {
	Name    string
	SQL     string
	Reads   []string
	Returns []string
	Note    string
}

var views = map[string]View{}

// Check is what is wrong with v on its own, nil when nothing is: a view
// needs a name, SQL in the subset, the tables it reads, each named in its
// SQL, and the columns it returns, each named once.
func (v View) Check() error {
	var errs []error
	if v.Name == "" {
		errs = append(errs, errors.New("a view has no name"))
	}
	if strings.TrimSpace(v.SQL) == "" {
		errs = append(errs, fmt.Errorf("view %s has no SQL", v.Name))
	} else if err := Lint("view "+v.Name, v.SQL); err != nil {
		errs = append(errs, err)
	}
	if len(v.Reads) == 0 {
		errs = append(errs, fmt.Errorf("view %s reads no table", v.Name))
	}
	code := blanked(v.SQL)
	for i, r := range v.Reads {
		if r == "" || slices.Contains(v.Reads[:i], r) {
			errs = append(errs, fmt.Errorf("view %s: a table it reads, %q, is unnamed or named twice", v.Name, r))
			continue
		}
		if !regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(r) + `\b`).MatchString(code) {
			errs = append(errs, fmt.Errorf("view %s says it reads %s, which its SQL does not name", v.Name, r))
		}
	}
	if len(v.Returns) == 0 {
		errs = append(errs, fmt.Errorf("view %s returns no column", v.Name))
	}
	for i, c := range v.Returns {
		if c == "" || slices.Contains(v.Returns[:i], c) {
			errs = append(errs, fmt.Errorf("view %s: column %q is unnamed or named twice", v.Name, c))
		}
	}
	return errors.Join(errs...)
}

// AddView adds v to the schema once it checks, its name is no table's or
// view's already, and every table it reads is registered, as a table or a
// view. A view that does not is refused, named with what it reads that the
// registry does not hold, and is not added.
func AddView(v View) error {
	if err := v.Check(); err != nil {
		return err
	}
	mu.Lock()
	defer mu.Unlock()
	_, table := tables[v.Name]
	if _, view := views[v.Name]; table || view {
		return fmt.Errorf("view %s: the name is registered already", v.Name)
	}
	var errs []error
	for _, r := range v.Reads {
		_, table := tables[r]
		if _, view := views[r]; !table && !view {
			errs = append(errs, fmt.Errorf("view %s reads %s, which is no registered table or view", v.Name, r))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	views[v.Name] = v
	return nil
}

// RegisterView is AddView from a view's file's init: a view that is
// refused is a program that does not start, saying why. A file of views
// sorts after the tables' files (views_*.go), so the tables it reads are
// registered first.
func RegisterView(v View) {
	if err := AddView(v); err != nil {
		panic(fmt.Sprintf("record: %v", err))
	}
}

// Views are every registered view, by name.
func Views() []View {
	mu.Lock()
	defer mu.Unlock()
	out := make([]View, 0, len(views))
	for _, v := range views {
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b View) int { return strings.Compare(a.Name, b.Name) })
	return out
}
