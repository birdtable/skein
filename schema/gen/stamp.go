// Package gen is where every generator of the public schema takes its
// version stamp (13.5, 7.9 deliverable 9): the store's user_version, the
// OpenAPI document's info.version, each JSON Schema's $id, the event
// envelope's v and the OTLP schema URL, all from schema.Version and nowhere
// else, so a client asking which version gets one answer from every
// artifact. Read parses a stamp back as a reader would, and the package's
// TestVersionAgrees holds every stamp to schema.Version.
package gen

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/birdtable/skein/schema"
)

// The artifacts that carry the version, by the name a stamp gives.
const (
	DDL        = "ddl"         // the store's PRAGMA user_version
	OpenAPI    = "openapi"     // the OpenAPI document's info.version
	JSONSchema = "json-schema" // each JSON Schema's $id
	Envelope   = "envelope"    // the event envelope's v (002 D11)
	OTLP       = "otlp"        // the OTLP resource's schema URL
)

// The prefixes of the two stamps written as URIs: no domain is decided for
// skein's schemas, so they are URNs, a URI that needs none.
const (
	jsonSchemaPrefix = "urn:skein:schema:"
	otlpPrefix       = "urn:skein:otlp:"
)

// A Stamp is where one artifact names the version and what it writes there.
type Stamp struct {
	Artifact string // one of the artifact names above
	Field    string // where in the artifact it is written
	Value    string // what the artifact writes, as text
}

// UserVersion is the store's user_version: major*1000 + minor (009 D7,
// "Versions"), since a patch changes no shape a store holds.
func UserVersion() int {
	v := schema.Current()
	return v.Major*1000 + v.Minor
}

// OpenAPIVersion is the OpenAPI document's info.version: the whole version.
func OpenAPIVersion() string { return schema.Version }

// JSONSchemaID is the $id of the JSON Schema of name, a shape of the record
// schema: the whole version, then the shape.
func JSONSchemaID(name string) string { return jsonSchemaPrefix + schema.Version + ":" + name }

// EnvelopeV is the event envelope's v: the major, since a key removed or
// renamed bumps it and a key added does not (002 D11).
func EnvelopeV() int { return schema.Current().Major }

// OTLPSchemaURL is the schema URL of skein's OTLP resource: the whole version.
func OTLPSchemaURL() string { return otlpPrefix + schema.Version }

// Stamps are every artifact's stamp, one each, in the order above.
func Stamps() []Stamp {
	return []Stamp{
		{DDL, "PRAGMA user_version", strconv.Itoa(UserVersion())},
		{OpenAPI, "info.version", OpenAPIVersion()},
		{JSONSchema, "$id", JSONSchemaID("record")},
		{Envelope, "v", strconv.Itoa(EnvelopeV())},
		{OTLP, "schema_url", OTLPSchemaURL()},
	}
}

// errStamp is a stamp its artifact's reader can't read.
var errStamp = errors.New("not a version stamp")

// Read is the version s names, read as its artifact's reader reads it, and
// how many of the version's numbers the stamp carries: 3 for the whole
// version, 2 for the store's major and minor, 1 for the envelope's major.
func Read(s Stamp) (schema.Semver, int, error) {
	bad := func() (schema.Semver, int, error) {
		return schema.Semver{}, 0, fmt.Errorf("%s %s %q: %w", s.Artifact, s.Field, s.Value, errStamp)
	}
	switch s.Artifact {
	case DDL:
		n, err := strconv.Atoi(s.Value)
		if err != nil || n < 0 || s.Value != strconv.Itoa(n) {
			return bad()
		}
		return schema.Semver{Major: n / 1000, Minor: n % 1000}, 2, nil
	case Envelope:
		n, err := strconv.Atoi(s.Value)
		if err != nil || n < 0 || s.Value != strconv.Itoa(n) {
			return bad()
		}
		return schema.Semver{Major: n}, 1, nil
	case OpenAPI:
		v, err := schema.Parse(s.Value)
		if err != nil {
			return bad()
		}
		return v, 3, nil
	case JSONSchema:
		rest, ok := strings.CutPrefix(s.Value, jsonSchemaPrefix)
		ver, name, named := strings.Cut(rest, ":")
		v, err := schema.Parse(ver)
		if !ok || !named || name == "" || err != nil {
			return bad()
		}
		return v, 3, nil
	case OTLP:
		rest, ok := strings.CutPrefix(s.Value, otlpPrefix)
		v, err := schema.Parse(rest)
		if !ok || err != nil {
			return bad()
		}
		return v, 3, nil
	}
	return bad()
}

// Agrees is whether v, read from a stamp carrying parts of the version's
// numbers, names want in those parts.
func Agrees(v schema.Semver, parts int, want schema.Semver) bool {
	switch parts {
	case 3:
		return v == want
	case 2:
		return v.Major == want.Major && v.Minor == want.Minor
	case 1:
		return v.Major == want.Major
	}
	return false
}
