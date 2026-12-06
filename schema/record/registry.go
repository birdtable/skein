package record

import (
	"fmt"
	"slices"
	"strings"
	"sync"
)

var (
	mu     sync.Mutex
	tables = map[string]Table{}
)

// Register adds t to the schema. Each table's file calls it from init, so
// a table that does not check, or a name taken twice, is a program that
// does not start: it panics, naming what is wrong.
func Register(t Table) {
	if err := t.Check(); err != nil {
		panic(fmt.Sprintf("record: %v", err))
	}
	mu.Lock()
	defer mu.Unlock()
	if _, ok := tables[t.Name]; ok {
		panic(fmt.Sprintf("record: table %s is registered twice", t.Name))
	}
	tables[t.Name] = t
}

// Tables are every registered table, by name.
func Tables() []Table {
	mu.Lock()
	defer mu.Unlock()
	out := make([]Table, 0, len(tables))
	for _, t := range tables {
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b Table) int { return strings.Compare(a.Name, b.Name) })
	return out
}
