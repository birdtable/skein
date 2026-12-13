package warmed

// HashOn is hashOn, for the test of a platform this binary was not built for.
func HashOn(platform, root string, inputs []string) (string, error) {
	return hashOn(platform, root, inputs)
}
