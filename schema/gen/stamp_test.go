package gen

import (
	"slices"
	"testing"

	"github.com/birdtable/skein/schema"
)

// Every artifact that names the version names schema.Version: each stamp is
// read back as its artifact's reader reads it, and must agree in every
// number it carries. Each of the five artifacts has its stamp.
//
// What it costs when this fails: the OpenAPI document says one version and
// the store another, and a client asking which version it talks to gets two
// answers (13.5).
func TestVersionAgrees(t *testing.T) {
	t.Parallel()
	want := schema.Current()
	var seen []string
	for _, s := range Stamps() {
		seen = append(seen, s.Artifact)
		v, parts, err := Read(s)
		if err != nil {
			t.Errorf("%v", err)
			continue
		}
		if !Agrees(v, parts, want) {
			t.Errorf("%s %s is %q, which names %s in its %d numbers; schema.Version is %s", s.Artifact, s.Field, s.Value, v, parts, schema.Version)
		}
	}
	if all := []string{DDL, OpenAPI, JSONSchema, Envelope, OTLP}; !slices.Equal(seen, all) {
		t.Errorf("the stamps are %v, want one for each of %v", seen, all)
	}
}

// v1's stamps, as each artifact writes them.
func TestTheStampsOfOneZeroZero(t *testing.T) {
	t.Parallel()
	if UserVersion() != 1000 || OpenAPIVersion() != "1.0.0" || EnvelopeV() != 1 ||
		JSONSchemaID("record") != "urn:skein:schema:1.0.0:record" || OTLPSchemaURL() != "urn:skein:otlp:1.0.0" {
		t.Errorf("v1's stamps: %+v", Stamps())
	}
}

// Read refuses a stamp its artifact's reader would not read, rather than
// reading it as some version, so a malformed stamp can't pass as agreeing.
func TestReadRefusesAMalformedStamp(t *testing.T) {
	t.Parallel()
	for _, s := range []Stamp{
		{DDL, "PRAGMA user_version", "1.0"},
		{DDL, "PRAGMA user_version", "-1000"},
		{Envelope, "v", "v1"},
		{OpenAPI, "info.version", "1.0"},
		{JSONSchema, "$id", "urn:skein:schema:1.0.0"},
		{JSONSchema, "$id", "https://example.com/1.0.0:record"},
		{OTLP, "schema_url", "urn:skein:otlp:1"},
		{"nothing", "x", "1.0.0"},
	} {
		if v, n, err := Read(s); err == nil {
			t.Errorf("Read(%+v) = %v in %d numbers, want it refused", s, v, n)
		}
	}
	if v, n, err := Read(Stamp{DDL, "PRAGMA user_version", "2001"}); err != nil || n != 2 || v != (schema.Semver{Major: 2, Minor: 1}) {
		t.Errorf("user_version 2001: %v in %d, %v; want 2.1 in 2", v, n, err)
	}
}
