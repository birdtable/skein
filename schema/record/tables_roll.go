package record

// The rollup and the reference table: minutes, one session's
// minute of one model, held equal to minutes_v; and prices, one model's
// price from one day on, global and not per machine. Both are 009's as
// today (internal/index's schema), and minutes adds engine_tokens and
// team_tokens, skein's own and a team's share of the minute (12.2 "What it
// cost"), 0 until a feeder fills them. A count starts at 0; a price that is
// not known is NULL, never 0. Both keys are text and integer columns
// that 009 declares WITHOUT ROWID in SQLite.

// Their column defaults: a count's, the model of a row with none (a
// prompt's or a compaction's), and a price's currency.
var (
	rollZero     = "0"
	rollNoModel  = "''"
	rollCurrency = "'USD'"
)

// init registers minutes and prices, as registry.go asks of each table's
// file. Their column names repeat because tables share them.
//
//nolint:gochecknoinits,goconst // registry.go's rule; column names, not magic values
func init() {
	Register(Table{
		Name: "minutes", Kind: Rollup, PrimaryKey: []string{"session_id", "minute_at", "model"},
		Note: "one session's minute of one model, held equal to minutes_v; WITHOUT ROWID in SQLite",
		Columns: []Column{
			{Name: "session_id", Type: Text},
			{Name: "minute_at", Type: Time, Check: "minute_at % 60000 = 0", Note: "the minute's start, Unix milliseconds"},
			{Name: "model", Type: Text, Default: &rollNoModel, Note: "'' for prompts and compactions, which have no model"},
			{Name: "tokens_in", Type: Integer, Default: &rollZero},
			{Name: "tokens_out", Type: Integer, Default: &rollZero},
			{Name: "thinking", Type: Integer, Default: &rollZero},
			{Name: "cache_read", Type: Integer, Default: &rollZero},
			{Name: "cache_write", Type: Integer, Default: &rollZero},
			{Name: "prompts", Type: Integer, Default: &rollZero},
			{Name: "calls", Type: Integer, Default: &rollZero},
			{Name: "actions", Type: Integer, Default: &rollZero},
			{Name: "errors", Type: Integer, Default: &rollZero},
			{Name: "compactions", Type: Integer, Default: &rollZero},
			{Name: "context_max", Type: Integer, Default: &rollZero, Note: "the largest context of a call in the minute"},
			{Name: "engine_tokens", Type: Integer, Default: &rollZero, Note: "skein's own share; not fed"},
			{Name: "team_tokens", Type: Integer, Default: &rollZero, Note: "a team's hooks' and rules' share; not fed"},
		},
	})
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
