package compat

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// methods are the operations a path item may hold, in the order OpenAPI lists them.
var methods = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"} //nolint:gochecknoglobals // a fixed set, read only

// OpenAPI is every difference between two versions of an OpenAPI 3 document
// in JSON, by route, parameter and body, each classed for a client of the
// old one (#2764; 6.2, ruling 30):
//
//   - breaking: a route or a method removed, a parameter removed or made
//     required (a new one or an old one), a request or response body, a
//     status or a media type removed, a request body added or made required,
//     and any breaking change of a schema;
//   - additive: a new route, method, status or media type, a new optional
//     parameter or request body, a parameter or body made optional, and any
//     additive change of a schema.
//
// A schema, in a parameter, a body or components/schemas, is judged by
// JSONSchema, which reads a removed response field as breaking and a new one
// as additive; a response field added as required is breaking there too, the
// conservative side. A $ref is not followed into a schema: components/schemas
// is compared by name, so a change to a shared schema is said once, at the
// component. A $ref to a parameter, request body or response in components
// is read as the thing it names. Each change carries the JSON pointer of its
// place, a parameter by its in and name (/parameters/query:limit) and not its
// index in the list. Summaries, operation ids, tags, servers and the like
// change nothing.
func OpenAPI(old, next []byte) (Verdict, error) {
	o, err := openapi(old)
	if err != nil {
		return Verdict{}, fmt.Errorf("the old OpenAPI document: %w", err)
	}
	n, err := openapi(next)
	if err != nil {
		return Verdict{}, fmt.Errorf("the new OpenAPI document: %w", err)
	}
	w := oas{old: o, next: n}
	w.paths(asMap(o["paths"]), asMap(n["paths"]))
	w.named("/components/schemas", asMap(asMap(o["components"])["schemas"]), asMap(asMap(n["components"])["schemas"]))
	return Verdict{Changes: sorted(w.out)}, nil
}

// openapi decodes one document: a JSON object with a paths object.
func openapi(b []byte) (map[string]any, error) {
	v, err := decode(b)
	if err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("a document is an object, not %s", text(v))
	}
	if _, ok := m["paths"].(map[string]any); !ok {
		return nil, fmt.Errorf("it has no paths object")
	}
	return m, nil
}

// oas judges the two documents; it reads each side's components to follow
// a $ref and uses the schema judge for every schema.
type oas struct {
	judge
	old, next map[string]any
}

// deref is v read as what a $ref into its document's components names, one
// step, or v where it is none.
func deref(doc map[string]any, v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	ref, ok := m["$ref"].(string)
	if !ok {
		return v
	}
	rest, ok := strings.CutPrefix(ref, "#/components/")
	if !ok {
		return v
	}
	kind, name, ok := strings.Cut(rest, "/")
	if !ok {
		return v
	}
	if t, ok := asMap(asMap(doc["components"])[kind])[name]; ok {
		return t
	}
	return v
}

func (w *oas) paths(o, n map[string]any) {
	for _, k := range union(o, n) {
		ov, oin := o[k]
		nv, nin := n[k]
		p := "/paths/" + escape(k)
		switch {
		case !nin:
			w.add(p, Breaking, "route removed", nil, nil)
		case !oin:
			w.add(p, Additive, "route added", nil, nil)
		default:
			w.item(p, asMap(ov), asMap(nv))
		}
	}
}

// item compares one route's path items, method by method.
func (w *oas) item(ptr string, o, n map[string]any) {
	for _, m := range methods {
		ov, oin := o[m]
		nv, nin := n[m]
		p := ptr + "/" + m
		switch {
		case !oin && !nin:
		case !nin:
			w.add(p, Breaking, "method removed", nil, nil)
		case !oin:
			w.add(p, Additive, "method added", nil, nil)
		default:
			w.operation(p, asMap(ov), asMap(nv), asList(o["parameters"]), asList(n["parameters"]))
		}
	}
}

func (w *oas) operation(ptr string, o, n map[string]any, oShared, nShared []any) {
	w.parameters(ptr+"/parameters", w.params(w.old, oShared, o), w.params(w.next, nShared, n))
	w.body(ptr+"/requestBody", deref(w.old, o["requestBody"]), deref(w.next, n["requestBody"]))
	w.responses(ptr+"/responses", asMap(o["responses"]), asMap(n["responses"]))
}

// params is an operation's parameters by their in and name: the route's own,
// and the operation's, which win over them.
func (w *oas) params(doc map[string]any, shared []any, op map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, l := range [][]any{shared, asList(op["parameters"])} {
		for _, e := range l {
			m := asMap(deref(doc, e))
			in, _ := m["in"].(string)     //nolint:errcheck // not a string is none
			name, _ := m["name"].(string) //nolint:errcheck // not a string is none
			out[in+":"+name] = m
		}
	}
	return out
}

// isRequired is whether a parameter or a body must be sent: a path
// parameter always must.
func isRequired(m map[string]any) bool {
	r, _ := m["required"].(bool) //nolint:errcheck // not a bool is false
	return r || m["in"] == "path"
}

func (w *oas) parameters(ptr string, o, n map[string]map[string]any) {
	keys := slices.Collect(maps.Keys(o))
	for k := range n {
		if _, ok := o[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		ov, oin := o[k]
		nv, nin := n[k]
		p := ptr + "/" + escape(k)
		switch {
		case !nin:
			w.add(p, Breaking, "parameter removed", nil, nil)
		case !oin && isRequired(nv):
			w.add(p, Breaking, "added, required", nil, nil)
		case !oin:
			w.add(p, Additive, "added", nil, nil)
		default:
			switch was, now := isRequired(ov), isRequired(nv); {
			case !was && now:
				w.add(p, Breaking, "required", nil, nil)
			case was && !now:
				w.add(p, Additive, "optional", nil, nil)
			}
			ovs, oks := ov["schema"]
			nvs, nks := nv["schema"]
			if oks || nks {
				w.schema(p+"/schema", orTrue(ovs, oks), orTrue(nvs, nks), false)
			}
		}
	}
}

// body compares a request body: one added or made required breaks a client
// that sends none, and one removed a client that sends it.
func (w *oas) body(ptr string, o, n any) {
	om, nm := asMap(o), asMap(n)
	switch {
	case o == nil && n == nil:
	case n == nil:
		w.add(ptr, Breaking, "request body removed", nil, nil)
	case o == nil && isRequired(nm):
		w.add(ptr, Breaking, "added, required", nil, nil)
	case o == nil:
		w.add(ptr, Additive, "added", nil, nil)
	default:
		switch was, now := isRequired(om), isRequired(nm); {
		case !was && now:
			w.add(ptr, Breaking, "required", nil, nil)
		case was && !now:
			w.add(ptr, Additive, "optional", nil, nil)
		}
		w.content(ptr+"/content", asMap(om["content"]), asMap(nm["content"]))
	}
}

func (w *oas) responses(ptr string, o, n map[string]any) {
	for _, k := range union(o, n) {
		ov, oin := o[k]
		nv, nin := n[k]
		p := ptr + "/" + escape(k)
		switch {
		case !nin:
			w.add(p, Breaking, "response removed", nil, nil)
		case !oin:
			w.add(p, Additive, "response added", nil, nil)
		default:
			w.content(p+"/content", asMap(asMap(deref(w.old, ov))["content"]), asMap(asMap(deref(w.next, nv))["content"]))
		}
	}
}

// content compares the media types of a body or a response, and the schema
// of each.
func (w *oas) content(ptr string, o, n map[string]any) {
	for _, k := range union(o, n) {
		ov, oin := o[k]
		nv, nin := n[k]
		p := ptr + "/" + escape(k)
		switch {
		case !nin:
			w.add(p, Breaking, "media type removed", nil, nil)
		case !oin:
			w.add(p, Additive, "media type added", nil, nil)
		default:
			os, oks := asMap(ov)["schema"]
			ns, nks := asMap(nv)["schema"]
			if oks || nks {
				w.schema(p+"/schema", orTrue(os, oks), orTrue(ns, nks), false)
			}
		}
	}
}
