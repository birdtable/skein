package compat

import (
	"fmt"
	"slices"
	"strings"
)

// classKeyword is the extension keyword that gives a property its key class,
// and aliasKeyword the one that says a property is the new name of an old one.
const (
	classKeyword = "x-skein-class"
	aliasKeyword = "x-skein-alias-of"
)

// keyClasses are the words a key class may be. internal/domain/roster/internal/classes
// is their source (its All and names); this module cannot import it, so a
// change there is a change here. A property with no class is an override,
// the class a key without one has.
var keyClasses = map[string]bool{ //nolint:gochecknoglobals // a fixed set, read only
	"override": true, "strictest": true, "grant": true, "deny": true, "accumulate": true, "locked": true,
}

// noClass is the class of a property that names none.
const noClass = "override"

// Config is every difference between two versions of a configuration table's
// JSON Schema, each classed for a roster written against the old one (#2767):
// JSONSchema's verdict, and on top of it the key classes.
//
// A key's class is the "x-skein-class" keyword on its property, one of the
// words in keyClasses. Besides JSONSchema's changes:
//
//   - breaking: a property whose class changes (every move between classes
//     changes what a lower layer may do), and a property removed with no
//     alias;
//   - additive: a property removed that a new one is the alias of, and a new
//     optional property, as in JSONSchema.
//
// An alias is a second property name carrying "x-skein-alias-of" with the
// old name: the old key is read as the new one, so it is not removed, and a
// class that differs between the two is a class change. Keeping the old name
// is no removal either. A class word outside keyClasses, or a class or an
// alias that is not a string, is an error and no verdict. Only properties
// are read, to any depth, by "properties" alone; the two keywords are
// extensions, so JSONSchema's own "changed" for them is dropped.
func Config(old, next []byte) (Verdict, error) {
	v, err := JSONSchema(old, next)
	if err != nil {
		return Verdict{}, err
	}
	o, _ := decode(old)  //nolint:errcheck // JSONSchema decoded it
	n, _ := decode(next) //nolint:errcheck // JSONSchema decoded it
	oc, err := classesOf("the old schema", "", o)
	if err != nil {
		return Verdict{}, err
	}
	nc, err := classesOf("the new schema", "", n)
	if err != nil {
		return Verdict{}, err
	}
	var w judge
	for _, c := range v.Changes {
		if i := strings.LastIndex(c.Pointer, "/"); c.Kind == "changed" && (c.Pointer[i+1:] == classKeyword || c.Pointer[i+1:] == aliasKeyword) {
			continue
		}
		if _, kept := nc.class[c.Pointer]; c.Kind == "removed" && !kept && nc.alias[c.Pointer] != "" {
			continue
		}
		w.out = append(w.out, c)
	}
	for _, p := range slices.Sorted(mapKeys(oc.class)) {
		was := oc.class[p]
		to := p
		now, kept := nc.class[p]
		if !kept {
			if to = nc.alias[p]; to == "" {
				continue
			}
			now = nc.class[to]
			w.add(p, Additive, "renamed", p, to)
		}
		if was != now {
			w.add(to, Breaking, "class changed", was, now)
		}
	}
	return Verdict{Changes: sorted(w.out)}, nil
}

// A keyed is a schema's properties by pointer: each one's class, and how the
// aliases among them point.
type keyed struct {
	class map[string]string
	// alias is, by an old property's pointer, the pointer of the property
	// that carries x-skein-alias-of its name.
	alias map[string]string
}

func mapKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// classesOf reads every property's class below ptr, an error for a word that
// is none of keyClasses.
func classesOf(who, ptr string, schema any) (keyed, error) {
	k := keyed{class: map[string]string{}, alias: map[string]string{}}
	return k, k.read(who, ptr, schema)
}

func (k keyed) read(who, ptr string, schema any) error {
	props := asMap(asMap(schema)["properties"])
	for _, name := range slices.Sorted(mapKeys(props)) {
		p := ptr + "/properties/" + escape(name)
		prop := asMap(props[name])
		class := noClass
		if raw, ok := prop[classKeyword]; ok {
			s, isStr := raw.(string)
			if !isStr || !keyClasses[s] {
				return fmt.Errorf("%s: %s at %s is %s, not one of %s", who, classKeyword, p, text(raw), strings.Join(slices.Sorted(mapKeys(keyClasses)), ", "))
			}
			class = s
		}
		k.class[p] = class
		if raw, ok := prop[aliasKeyword]; ok {
			s, isStr := raw.(string)
			if !isStr {
				return fmt.Errorf("%s: %s at %s is %s, not a property name", who, aliasKeyword, p, text(raw))
			}
			old := ptr + "/properties/" + escape(s)
			k.alias[old] = p
		}
		if err := k.read(who, p, prop); err != nil {
			return err
		}
	}
	return nil
}
