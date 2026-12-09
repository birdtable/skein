package cmd

// Arrive draws the banner once a run, where the session paints and is wide
// enough, and says whether one is on the screen. Never for a screen reader
// (ACCESSIBLE, --accessible): it would read the braille and the block letters
// a cell at a time, and go-console draws its banner there (G-129), so the
// caller prints its plain heading instead.
func Arrive(version string) bool {
	if con.Accessible() {
		return false
	}
	return con.Arrive(Brand(), version)
}
