package compat

import (
	"os"
	"strings"
	"testing"
)

func openapiFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// lines is each change of v as Change.String says it.
func lines(v Verdict) []string {
	var out []string
	for _, c := range v.Changes {
		out = append(out, c.String())
	}
	return out
}

// #2764: OpenAPI classes each difference between two versions of the
// frozen API document by route, parameter and body: a route, a method, a
// status or a media type removed, a parameter made required or added
// required, and a response field removed are breaking; a new route or
// method, an optional parameter and a new response field are additive.
// The two documents in testdata hold one of each, and a table below
// changes the old one by a single edit.
//
// What it costs when this fails: the freeze passes a removed route or a
// newly required parameter, and a client of the old API fails, or it holds
// back a change that only adds.
func TestOpenAPI(t *testing.T) {
	t.Parallel()
	old := openapiFile(t, "openapi_old.json")
	edit := func(pairs ...string) string {
		t.Helper()
		s := old
		for i := 0; i+1 < len(pairs); i += 2 {
			if !strings.Contains(s, pairs[i]) {
				t.Fatalf("the old document holds no %q", pairs[i])
			}
			s = strings.Replace(s, pairs[i], pairs[i+1], 1)
		}
		return s
	}
	const limit = `{"name": "limit", "in": "query", "schema": {"type": "integer", "minimum": 1}}`
	const health = `    "/health": {
      "get": {"responses": {"200": {"description": "ok"}}}
    }`
	cases := []struct {
		name, new string
		want      []string
	}{
		{"the same", old, nil},
		{"annotations only", edit(`"version": "1.0.0"`, `"version": "1.0.1"`, `"summary": "list the agents"`, `"summary": "the agents"`), nil},
		{"a route removed", edit(`,
`+health, ``),
			[]string{`breaking /paths/~1health: route removed`}},
		{"a method removed", edit(`      "delete": {"responses": {"204": {"description": "gone"}}}`, `      "head": {"responses": {"204": {"description": "gone"}}}`),
			[]string{`breaking /paths/~1agents~1{name}/delete: method removed`, `additive /paths/~1agents~1{name}/head: method added`}},
		{"a route added", edit(`"/health": {`, `"/ready": {"get": {"responses": {"200": {"description": "ok"}}}},
    "/health": {`),
			[]string{`additive /paths/~1ready: route added`}},
		{"a required parameter added", edit(limit+`,`, limit+`, {"name": "order", "in": "query", "required": true, "schema": {"type": "string"}},`),
			[]string{`breaking /paths/~1agents/get/parameters/query:order: added, required`}},
		{"an optional parameter added", edit(limit+`,`, limit+`, {"name": "order", "in": "query", "schema": {"type": "string"}},`),
			[]string{`additive /paths/~1agents/get/parameters/query:order: added`}},
		{"a parameter made required", edit(`{"name": "limit", "in": "query", "schema"`, `{"name": "limit", "in": "query", "required": true, "schema"`),
			[]string{`breaking /paths/~1agents/get/parameters/query:limit: required`}},
		{"a parameter made optional", edit(`"in": "query", "required": true, "schema": {"type": "string"}`, `"in": "query", "schema": {"type": "string"}`),
			[]string{`additive /paths/~1agents/get/parameters/query:project: optional`}},
		{"a parameter removed", edit(limit+`,`, ``),
			[]string{`breaking /paths/~1agents/get/parameters/query:limit: parameter removed`}},
		{"a parameter's type changed", edit(`"type": "integer", "minimum": 1}}`, `"type": "string", "minimum": 1}}`),
			[]string{`breaking /paths/~1agents/get/parameters/query:limit/schema/type: retyped ("integer" -> "string")`}},
		{"a response field removed", edit(`"state": {"type": "string"}, `, ``),
			[]string{`breaking /components/schemas/Agent/properties/state: removed ({"type":"string"} -> none)`}},
		{"a response field added", edit(`"kind": {"type": "string"}`, `"kind": {"type": "string"}, "machine": {"type": "string"}`),
			[]string{`additive /components/schemas/Agent/properties/machine: added (none -> {"type":"string"})`}},
		{"a response status removed", edit(`,
          "404": {"description": "no such project"}`, ``),
			[]string{`breaking /paths/~1agents/get/responses/404: response removed`}},
		{"a media type removed", edit(`"201": {"description": "made", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Agent"}}}}`, `"201": {"description": "made", "content": {"text/plain": {"schema": {"type": "string"}}}}`),
			[]string{`breaking /paths/~1agents/post/responses/201/content/application~1json: media type removed`, `additive /paths/~1agents/post/responses/201/content/text~1plain: media type added`}},
		{"a request body made optional", edit(`"requestBody": {"required": true,`, `"requestBody": {`),
			[]string{`additive /paths/~1agents/post/requestBody: optional`}},
		{"a request body removed", edit(`        "requestBody": {"required": true, "content": {"application/json": {"schema": {"$ref": "#/components/schemas/NewAgent"}}}},
`, ``),
			[]string{`breaking /paths/~1agents/post/requestBody: request body removed`}},
		{"a request field made required", edit(`"NewAgent": {"type": "object", "required": ["name"]`, `"NewAgent": {"type": "object", "required": ["name", "kind"]`),
			[]string{`breaking /components/schemas/NewAgent/required: required (none -> "kind")`}},
		{"a shared schema removed", edit(`      "AgentList": {"type": "array", "items": {"$ref": "#/components/schemas/Agent"}},
`, ``),
			[]string{`breaking /components/schemas/AgentList: removed ({"items":{"$ref":"#/components/schemas/Agent"},"type":"array"} -> none)`}},
		{"a path parameter of the route left out", edit(`      "parameters": [{"name": "name", "in": "path", "required": true, "schema": {"type": "string"}}],
`, ``),
			[]string{`breaking /paths/~1agents~1{name}/delete/parameters/path:name: parameter removed`, `breaking /paths/~1agents~1{name}/get/parameters/path:name: parameter removed`}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			v, err := OpenAPI([]byte(old), []byte(c.new))
			if err != nil {
				t.Fatal(err)
			}
			if got, want := strings.Join(lines(v), "\n"), strings.Join(c.want, "\n"); got != want {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
			if wantBreaking := strings.Contains("\n"+strings.Join(c.want, "\n"), "\nbreaking"); v.Breaking() != wantBreaking {
				t.Errorf("Breaking() is %v", v.Breaking())
			}
		})
	}

	t.Run("the two documents", func(t *testing.T) {
		t.Parallel()
		v, err := OpenAPI([]byte(old), []byte(openapiFile(t, "openapi_new.json")))
		if err != nil {
			t.Fatal(err)
		}
		want := []string{
			`additive /components/schemas/Agent/properties/machine: added (none -> {"type":"string"})`,
			`breaking /components/schemas/Agent/properties/state: removed ({"type":"string"} -> none)`,
			`breaking /components/schemas/NewAgent/properties/name/minLength: tightened (none -> 1)`,
			`additive /paths/~1agents/get/parameters/query:cursor: added`,
			`breaking /paths/~1agents/get/parameters/query:limit: required`,
			`breaking /paths/~1agents/get/parameters/query:order: added, required`,
			`breaking /paths/~1agents/get/responses/404: response removed`,
			`breaking /paths/~1agents~1{name}/delete: method removed`,
			`additive /paths/~1agents~1{name}/put: method added`,
			`additive /paths/~1agents~1{name}~1logs: route added`,
			`breaking /paths/~1health: route removed`,
		}
		if got := strings.Join(lines(v), "\n"); got != strings.Join(want, "\n") {
			t.Errorf("got:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
		}
		if got := len(v.Of(Additive)); got != 4 {
			t.Errorf("%d additive changes, want 4", got)
		}
	})
}

// A $ref to a parameter in components is read as the parameter it names, and
// a parameter of the operation wins over the route's.
func TestOpenAPIFollowsAParameterRef(t *testing.T) {
	t.Parallel()
	doc := func(required string) []byte {
		return []byte(`{"openapi": "3.1.0", "paths": {"/a": {"get": {"parameters": [{"$ref": "#/components/parameters/p"}], "responses": {}}}},
  "components": {"parameters": {"p": {"name": "p", "in": "query"` + required + `}}}}`)
	}
	v, err := OpenAPI(doc(``), doc(`, "required": true`))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(lines(v), "\n"), `breaking /paths/~1a/get/parameters/query:p: required`; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A document that is not JSON, not an object or holds no paths is refused,
// naming the side.
func TestOpenAPIRefusesABadDocument(t *testing.T) {
	t.Parallel()
	ok := `{"openapi": "3.1.0", "paths": {}}`
	for _, c := range []struct{ old, next, want string }{
		{`{`, ok, "the old OpenAPI document: "},
		{ok, `[]`, "the new OpenAPI document: a schema is an object or a boolean, not []"},
		{ok, `{"openapi": "3.1.0"}`, "the new OpenAPI document: it has no paths object"},
	} {
		if _, err := OpenAPI([]byte(c.old), []byte(c.next)); err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("%v, want %q", err, c.want)
		}
	}
}
