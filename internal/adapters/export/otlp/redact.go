package otlp

import (
	"crypto/sha256"
	"encoding/hex"
)

// What may leave: no prompt, tool input or tool output text is ever an exported
// attribute, only digests, sizes, names and numbers. The check is in the types, not a scrub of
// the finished bytes:
//
//   - Free text comes in only as a Content, whose text no code outside this file can read.
//     The encoder asks it for Exported, which is a digest and a size and nothing else.
//   - Every attribute key has a Class here, and the encoder's setters (number, bool, ident,
//     digest) each take one class. A key with no class, or a setter used on a key of another
//     class, makes Spans fail rather than send.
//
// A metric's key is classed here beside the spans' (#2599).

// A Class is what an attribute's value is, and so whether it may leave.
type Class string

// The four classes that may leave. There is no class for text a person or a model wrote.
const (
	ClassNumber Class = "number" // a count, a size, a time
	ClassBool   Class = "bool"
	ClassIdent  Class = "ident"  // a name or an id skein or the roster gave: agent, tool, model, run
	ClassDigest Class = "digest" // a hash of content, never the content
)

// The record's content classes (schema/record: class IN full, redacted, hash, pointer).
const (
	ContentFull     = "full"     // the text is held: export its digest and size
	ContentRedacted = "redacted" // the text was removed: export nothing
	ContentHash     = "hash"     // only a digest is held: export it, no size
	ContentPointer  = "pointer"  // the text is elsewhere: export nothing
)

// A Content is a free-text column of a row, a prompt or a tool's input or output, with the class
// the record gave it. Its text is private to this package.
type Content struct {
	class  string
	text   string
	digest string
}

// NewContent is a content of class, with the text held (full) or the digest held (hash). A class
// this does not know exports nothing.
func NewContent(class, text, digest string) Content { return Content{class, text, digest} }

// Exported is the digest and the size, in bytes, that may leave for this content: ok is false for
// a part that is not held or not known. full gives the digest of its text and its size; hash gives
// the digest it holds and no size; redacted, pointer and any other class give nothing.
func (c Content) Exported() (digest string, size int64, hasDigest, hasSize bool) {
	switch c.class {
	case ContentFull:
		sum := sha256.Sum256([]byte(c.text))
		return "sha256:" + hex.EncodeToString(sum[:]), int64(len(c.text)), true, true
	case ContentHash:
		return c.digest, 0, c.digest != "", false
	}
	return "", 0, false, false
}

// classes is every attribute key and what its value is. It is a function so no package variable
// holds it.
func classes() map[string]Class {
	return map[string]Class{
		"gen_ai.operation.name":          ClassIdent,
		"gen_ai.agent.name":              ClassIdent,
		"gen_ai.request.model":           ClassIdent,
		"gen_ai.response.model":          ClassIdent,
		"gen_ai.usage.input_tokens":      ClassNumber,
		"gen_ai.usage.output_tokens":     ClassNumber,
		"gen_ai.tool.name":               ClassIdent,
		"gen_ai.conversation.id":         ClassIdent,
		"skein.project":                  ClassIdent,
		"skein.machine":                  ClassIdent,
		"skein.run.id":                   ClassIdent,
		"skein.work_item":                ClassIdent,
		"skein.outcome":                  ClassIdent,
		"skein.stop_reason":              ClassIdent,
		"skein.usage.reasoning_tokens":   ClassNumber,
		"skein.usage.cache_read_tokens":  ClassNumber,
		"skein.usage.cache_write_tokens": ClassNumber,
		"skein.tool.mcp_server":          ClassIdent,
		"skein.tool.ok":                  ClassBool,
		"skein.tool.input.digest":        ClassDigest,
		"skein.tool.input.size":          ClassNumber,
		"skein.tool.output.digest":       ClassDigest,
		"skein.tool.output.size":         ClassNumber,
		"skein.prompt.digest":            ClassDigest,
		"skein.prompt.size":              ClassNumber,
		"service.name":                   ClassIdent,
		// The metrics (#2599): a metric's name is classed by the value its points carry.
		metricTokenUsage:    ClassNumber,
		metricDuration:      ClassNumber,
		metricCost:          ClassNumber,
		metricOverhead:      ClassNumber,
		"gen_ai.token.type": ClassIdent,
		"skein.cause_kind":  ClassIdent,
		"skein.method":      ClassIdent,
	}
}

// ClassOf is key's class, and whether it has one.
func ClassOf(key string) (Class, bool) {
	c, ok := classes()[key]
	return c, ok
}
