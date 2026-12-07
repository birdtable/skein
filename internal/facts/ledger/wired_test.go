package ledger

// the tests keep the ledger in the file, as the program is wired
func init() { Use(File{}) } //nolint:gochecknoinits // the Book of this test binary, wired once
