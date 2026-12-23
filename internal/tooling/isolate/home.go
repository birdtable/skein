package isolate

import "testing"

// Home makes dir the person's home for the rest of t, on whichever system it
// runs: Unix reads HOME and Windows USERPROFILE. A test that sets HOME alone
// keeps the home of whoever runs it on Windows, which gate oswords refuses.
func Home(t testing.TB, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}
