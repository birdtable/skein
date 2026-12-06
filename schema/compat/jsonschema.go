package compat

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
)

// JSONSchema is every difference between two JSON Schema documents, each
// classed for whoever holds the old one (#2761):
//
//   - breaking: a property removed or retyped, a property made required
//     (a new one or an old one), an enum value removed from a closed list or
//     added to it, a bound added or tightened, a constraint added or changed,
//     a subschema made false, or a keyword it does not know changed;
//   - additive: a new optional property, a type or bound widened, a
//     constraint dropped, a required property made optional, and an enum
//     value added to or removed from an open list.
//
// A list is open when the enum sits in an anyOf or oneOf beside a branch
// that names no enum and no const: the known values, and any other. Each
// change carries the JSON pointer of the keyword it is in. Annotations
// (title, description, examples, default and the like) change nothing.
func JSONSchema(old, next []byte) (Verdict, error) {
	o, err := decode(old)
	if err != nil {
		return Verdict{}, fmt.Errorf("the old schema: %w", err)
	}
	n, err := decode(next)
	if err != nil {
		return Verdict{}, fmt.Errorf("the new schema: %w", err)
	}
	var w judge
	w.schema("", o, n, false)
	return Verdict{Changes: sorted(w.out)}, nil
}

func decode(b []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	switch v.(type) {
	case map[string]any, bool:
		return v, nil
	}
	return nil, fmt.Errorf("a schema is an object or a boolean, not %s", text(v))
}

// annotations are the keywords that say something about a value and
// constrain nothing.
var annotations = map[string]bool{ //nolint:gochecknoglobals // a fixed set, read only
	"title": true, "description": true, "$comment": true, "examples": true, "default": true, "deprecated": true,
	"readOnly": true, "writeOnly": true, "$id": true, "$schema": true, "$anchor": true,
}

// lower and upper are the bounds by which way they tighten: a lower bound
// tightens as it rises, an upper one as it falls.
var (
	lower = map[string]bool{"minimum": true, "exclusiveMinimum": true, "minLength": true, "minItems": true, "minProperties": true, "minContains": true} //nolint:gochecknoglobals // a fixed set, read only
	upper = map[string]bool{"maximum": true, "exclusiveMaximum": true, "maxLength": true, "maxItems": true, "maxProperties": true, "maxContains": true} //nolint:gochecknoglobals // a fixed set, read only
)

type judge struct{ out []Change }

func (w *judge) add(ptr string, c Class, kind string, was, now any) {
	w.out = append(w.out, Change{Pointer: ptr, Class: c, Kind: kind, Old: text(was), New: text(now)})
}

// schema compares two subschemas at ptr; open is whether an enum here is an
// open list.
func (w *judge) schema(ptr string, o, n any, open bool) {
	if reflect.DeepEqual(o, n) {
		return
	}
	om, oObj := o.(map[string]any)
	nm, nObj := n.(map[string]any)
	switch {
	case oObj && nObj:
		w.object(ptr, om, nm, open)
	case n == false || o == true:
		w.add(ptr, Breaking, "tightened", o, n)
	default:
		w.add(ptr, Additive, "widened", o, n)
	}
}

func (w *judge) object(ptr string, o, n map[string]any, open bool) {
	for _, k := range union(o, n) {
		ov, oin := o[k]
		nv, nin := n[k]
		p := ptr + "/" + escape(k)
		switch {
		case annotations[k] || reflect.DeepEqual(ov, nv):
		case k == "type":
			w.types(p, ov, nv)
		case k == "properties":
			w.properties(p, asMap(ov), asMap(nv), names(n["required"]))
		case k == "required":
			w.required(p, ov, nv, asMap(o["properties"]), asMap(n["properties"]))
		case k == "enum":
			w.enum(p, ov, nv, open)
		case k == "items" || k == "additionalProperties" || k == "unevaluatedProperties":
			w.schema(p, orTrue(ov, oin), orTrue(nv, nin), false)
		case k == "$defs" || k == "definitions" || k == "patternProperties" || k == "dependentSchemas":
			w.named(p, asMap(ov), asMap(nv))
		case k == "anyOf" || k == "oneOf" || k == "allOf":
			w.branches(p, k == "allOf", ov, nv)
		case lower[k] || upper[k]:
			w.bound(p, lower[k], ov, oin, nv, nin)
		case k == "uniqueItems" || k == "pattern" || k == "format" || k == "multipleOf" || k == "const":
			if !nin || nv == false {
				w.add(p, Additive, "loosened", ov, nv)
			} else {
				w.add(p, Breaking, "tightened", ov, nv)
			}
		case k == "$ref":
			w.add(p, Breaking, "retyped", ov, nv)
		default:
			w.add(p, Breaking, "changed", ov, nv)
		}
	}
}

// types: each old type the new still allows (integer within number) is
// kept; one it does not is a retype, and only more is a widening.
func (w *judge) types(ptr string, o, n any) {
	os, ns := names(o), names(n)
	switch {
	case o == nil:
		w.add(ptr, Breaking, "retyped", o, n)
	case n == nil:
		w.add(ptr, Additive, "type widened", o, n)
	case slices.ContainsFunc(os, func(t string) bool {
		return !slices.Contains(ns, t) && (t != "integer" || !slices.Contains(ns, "number"))
	}):
		w.add(ptr, Breaking, "retyped", o, n)
	default:
		w.add(ptr, Additive, "type widened", o, n)
	}
}

func (w *judge) properties(ptr string, o, n map[string]any, required []string) {
	for _, k := range union(o, n) {
		ov, oin := o[k]
		nv, nin := n[k]
		p := ptr + "/" + escape(k)
		switch {
		case !nin:
			w.add(p, Breaking, "removed", ov, nil)
		case !oin && slices.Contains(required, k):
			w.add(p, Breaking, "added, required", nil, nv)
		case !oin:
			w.add(p, Additive, "added", nil, nv)
		default:
			w.schema(p, ov, nv, false)
		}
	}
}

// required: a name made required breaks a document without it; one made
// optional widens. A property added or removed with it is said once, at the
// property.
func (w *judge) required(ptr string, o, n any, oProps, nProps map[string]any) {
	or, nr := names(o), names(n)
	for _, k := range nr {
		_, wasProp := oProps[k]
		if !slices.Contains(or, k) && (wasProp || nProps[k] == nil) {
			w.add(ptr, Breaking, "required", nil, k)
		}
	}
	for _, k := range or {
		if _, isProp := nProps[k]; !slices.Contains(nr, k) && (isProp || oProps[k] == nil) {
			w.add(ptr, Additive, "optional", k, nil)
		}
	}
}

func (w *judge) enum(ptr string, o, n any, open bool) {
	if o == nil || n == nil {
		if n == nil {
			w.add(ptr, Additive, "loosened", o, n)
		} else {
			w.add(ptr, Breaking, "tightened", o, n)
		}
		return
	}
	os, ns := texts(o), texts(n)
	for _, v := range os {
		if !slices.Contains(ns, v) {
			w.out = append(w.out, Change{Pointer: ptr, Class: listClass(open, Additive, Breaking), Kind: "enum value removed", Old: v})
		}
	}
	for _, v := range ns {
		if !slices.Contains(os, v) {
			w.out = append(w.out, Change{Pointer: ptr, Class: listClass(open, Additive, Breaking), Kind: "enum value added", New: v})
		}
	}
}

func listClass(open bool, ifOpen, ifClosed Class) Class {
	if open {
		return ifOpen
	}
	return ifClosed
}

func (w *judge) named(ptr string, o, n map[string]any) {
	for _, k := range union(o, n) {
		ov, oin := o[k]
		nv, nin := n[k]
		switch p := ptr + "/" + escape(k); {
		case !nin:
			w.add(p, Breaking, "removed", ov, nil)
		case !oin:
			w.add(p, Additive, "added", nil, nv)
		default:
			w.schema(p, ov, nv, false)
		}
	}
}

// branches compares anyOf, oneOf and allOf branch by branch. A branch more
// of anyOf or oneOf widens and one fewer narrows; allOf the other way. An
// enum in an anyOf or oneOf beside a free branch is an open list.
func (w *judge) branches(ptr string, all bool, o, n any) {
	ob, nb := asList(o), asList(n)
	open := !all && slices.ContainsFunc(nb, func(b any) bool {
		m, ok := b.(map[string]any)
		return ok && m["enum"] == nil && m["const"] == nil
	})
	for i := range max(len(ob), len(nb)) {
		p := fmt.Sprintf("%s/%d", ptr, i)
		switch {
		case i >= len(nb):
			w.add(p, listClass(all, Additive, Breaking), "branch removed", ob[i], nil)
		case i >= len(ob):
			w.add(p, listClass(all, Breaking, Additive), "branch added", nil, nb[i])
		default:
			w.schema(p, ob[i], nb[i], open)
		}
	}
}

func (w *judge) bound(ptr string, isLower bool, o any, oin bool, n any, nin bool) {
	of, oNum := number(o)
	nf, nNum := number(n)
	switch {
	case !nin:
		w.add(ptr, Additive, "loosened", o, n)
	case !oin:
		w.add(ptr, Breaking, "tightened", o, n)
	case !oNum || !nNum:
		w.add(ptr, Breaking, "changed", o, n)
	case (nf > of) == isLower:
		w.add(ptr, Breaking, "tightened", o, n)
	default:
		w.add(ptr, Additive, "widened", o, n)
	}
}

func number(v any) (float64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	f, err := n.Float64()
	return f, err == nil
}

// escape is a key as one step of a JSON pointer (RFC 6901).
func escape(k string) string { return strings.ReplaceAll(strings.ReplaceAll(k, "~", "~0"), "/", "~1") }

func orTrue(v any, in bool) any {
	if !in {
		return true
	}
	return v
}

func asMap(v any) map[string]any { m, _ := v.(map[string]any); return m } //nolint:errcheck // not an object is none

func asList(v any) []any { l, _ := v.([]any); return l } //nolint:errcheck // not a list is none

// names is a type or required keyword's strings: one, or a list of them.
func names(v any) []string {
	if s, ok := v.(string); ok {
		return []string{s}
	}
	var out []string
	for _, e := range asList(v) {
		if s, ok := e.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// texts is each value of a list as JSON.
func texts(v any) []string {
	var out []string
	for _, e := range asList(v) {
		out = append(out, text(e))
	}
	return out
}

func union(o, n map[string]any) []string {
	keys := slices.Collect(maps.Keys(o))
	for k := range n {
		if _, ok := o[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

// text is v as JSON, "" for nil.
func text(v any) string {
	if v == nil {
		return ""
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}
