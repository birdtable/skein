package record

// The store's own facts: each value of a field of an entity, as one source
// read it at one time, the shape of the kernel's spec.Fact. A fact is
// written once and kept; the same fact read again by the same source at the
// same time is the same row. seq is the order the store took the rows in,
// which a reader pages by; its value is the store's to give.

// init registers facts, as registry.go asks of each table's file.
//
//nolint:gochecknoinits,goconst // registry.go's rule; column names, not magic values
func init() {
	Register(Table{
		Name: "facts", Kind: Auxiliary, PrimaryKey: []string{"entity", "field", "source", "read_at"},
		Note: "one value of one field of one entity, as one source read it at one time",
		Columns: []Column{
			{Name: "seq", Type: Integer, Note: "the order the store took the row in, which a reader pages by"},
			{Name: "entity", Type: Text, Note: "what the fact is about"},
			{Name: "field", Type: Text, Note: "which of its fields"},
			{Name: "value", Type: Text, Note: "the field's value, as the source gave it"},
			{Name: "source", Type: Text, Note: "the source that read it"},
			{Name: "read_at", Type: Time, Note: "when the source read it"},
		},
	})
}
