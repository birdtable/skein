package ledger

// the tests keep the ledger in memory, the Book's fake
func init() { Use(&Memory{}) } //nolint:gochecknoinits // the Book of this test binary, wired once
