package record

// The reference table prices: one model's price from one day on, global
// and not per machine, 009's as today (internal/index's schema). A price
// that is not known is NULL, never 0. Its key is text columns that 009
// declares WITHOUT ROWID in SQLite. minutes, the rollup beside it once, is
// a view now (views_minutes.go).

// Its column default: a price's currency.
var rollCurrency = "'USD'" //nolint:gochecknoglobals // a column default, which the table takes by its address

// init registers prices, as registry.go asks of each table's file.
//
//nolint:gochecknoinits,goconst // registry.go's rule; column names, not magic values
func init() {
	Register(Table{
		Name: "prices", Kind: Reference, PrimaryKey: []string{"model", "from_day"},
		Note: "one model's price from one day on, global and not per machine; WITHOUT ROWID in SQLite",
		Columns: []Column{
			{Name: "model", Type: Text},
			{Name: "from_day", Type: Text, Check: "from_day GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'",
				Note: "the day the price holds from, YYYY-MM-DD"},
			{Name: "currency", Type: Text, Default: &rollCurrency},
			{Name: "per_mtok_in", Type: Decimal, Nullable: true},
			{Name: "per_mtok_out", Type: Decimal, Nullable: true},
			{Name: "per_mtok_cache_read", Type: Decimal, Nullable: true},
			{Name: "per_mtok_cache_5m", Type: Decimal, Nullable: true},
			{Name: "per_mtok_cache_1h", Type: Decimal, Nullable: true},
			{Name: "per_mtok_in_long", Type: Decimal, Nullable: true, Note: "past the long-context boundary"},
			{Name: "per_mtok_out_long", Type: Decimal, Nullable: true, Note: "past the long-context boundary"},
			{Name: "per_search", Type: Decimal, Nullable: true},
			{Name: "version", Type: Text, Nullable: true, Note: "the price list's version; NULL for a price from no list"},
		},
	})
}
