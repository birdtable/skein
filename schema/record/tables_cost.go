package record

// What it cost: one cause's share of one step's cost. The
// cause is skein's own three words, work, engine and team, so cause_kind
// has a CHECK list; cause_ref is free text, '' for work, else what caused
// it (brief, hook:<event>, refusal, note, message, cli:<command>, wake,
// hook:<name>, rule:<key>, adapter:<name>). Each share is counted from 0,
// and method says how it was had. Its key is three text columns, so 12.2
// declares it WITHOUT ROWID in SQLite. It stays empty. A line keeps its
// usage as measured whether or not a price is known: the money is
// PriceLine's, in US dollars beside the version of the price list it came
// from, and NULL where there is no price.

import "math/big"

// costZero and costNoRef are cost_lines' column defaults.
var (
	costZero  = "0"
	costNoRef = "''"
)

// init registers cost_lines, as registry.go asks of each table's file.
// Its column names repeat because tables share them.
//
//nolint:gochecknoinits,goconst // registry.go's rule; column names, not magic values
func init() {
	Register(Table{
		Name: "cost_lines", Kind: Fact, Class: ClassDetail, PrimaryKey: []string{"step_id", "cause_kind", "cause_ref"},
		Note: "one cause's share of one step's cost; WITHOUT ROWID in SQLite",
		Columns: []Column{
			{Name: "step_id", Type: Text},
			{Name: "cause_kind", Type: Text, Check: "cause_kind IN ('work', 'engine', 'team')"},
			{Name: "cause_ref", Type: Text, Default: &costNoRef,
				Note: "free text: '' for work; brief, hook:<event>, refusal, note, message, cli:<command>, wake, hook:<name>, rule:<key>, adapter:<name>"},
			{Name: "tokens_in", Type: Integer, Default: &costZero},
			{Name: "tokens_out", Type: Integer, Default: &costZero},
			{Name: "cache_read", Type: Integer, Default: &costZero},
			{Name: "cache_write", Type: Integer, Default: &costZero},
			{Name: "turns", Type: Integer, Default: &costZero,
				Note: "0 or 1 for the step; more for a cause that forced a turn, such as a wake"},
			{Name: "ms", Type: Integer, Default: &costZero},
			{Name: "method", Type: Text, Check: "method IN ('exact', 'measured', 'apportioned', 'estimated')"},
			{Name: "basis", Type: Text, Nullable: true, Note: "the rule used, for example bytes_share"},
			{Name: "vendor_units", Type: JSON, Nullable: true, Note: "the billing basis that paid"},
			{Name: "price_version", Type: Text, Nullable: true, Note: "the version of the price list the money came from"},
			{Name: "cost_usd", Type: Decimal, Nullable: true, Note: "NULL where there is no price, never 0"},
		},
	})
}

// Nanos is an amount of money in billionths of the currency's unit, as
// exact as a Decimal column.
type Nanos int64

// LineUsage is what one cost line used, in tokens. The line's cache_write
// is Cache5m and Cache1h together; each has a rate of its own.
type LineUsage struct {
	TokensIn, TokensOut, CacheRead, Cache5m, Cache1h int64
}

// Price is what a prices row says a line's tokens cost, each rate per
// million tokens; nil is a rate that is not known.
type Price struct {
	Currency                                       string // "" is the column's default, USD
	In, Out, CacheRead, CacheWrite5m, CacheWrite1h *Nanos
}

// PriceLine is what u cost at p in US dollars, to the nearest billionth.
// It is nil, never 0, where there is no price: no row, a row in another
// currency, no rate for a kind of token u used, or an amount a Nanos can't
// hold.
func PriceLine(u LineUsage, p *Price) *Nanos {
	if p == nil || (p.Currency != "" && p.Currency != "USD") {
		return nil
	}
	sum := new(big.Int)
	for _, part := range []struct {
		tokens int64
		rate   *Nanos
	}{
		{u.TokensIn, p.In},
		{u.TokensOut, p.Out},
		{u.CacheRead, p.CacheRead},
		{u.Cache5m, p.CacheWrite5m},
		{u.Cache1h, p.CacheWrite1h},
	} {
		if part.tokens == 0 {
			continue
		}
		if part.rate == nil {
			return nil
		}
		sum.Add(sum, new(big.Int).Mul(big.NewInt(part.tokens), big.NewInt(int64(*part.rate))))
	}
	const perMtok = 1_000_000
	sum.Add(sum, big.NewInt(perMtok/2)).Div(sum, big.NewInt(perMtok))
	if !sum.IsInt64() {
		return nil
	}
	money := Nanos(sum.Int64())
	return &money
}
