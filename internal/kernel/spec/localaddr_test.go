package spec

import "testing"

// A pipe's address is told from a socket's path by its own spelling, on
// every system.
//
// What it costs when this fails: the door asks a mode of a pipe and the
// Engine never starts, or the client walks a pipe's name as a folder and
// refuses the Engine it should trust.
func TestAPipesAddressIsToldFromASocketsPath(t *testing.T) {
	t.Parallel()
	cases := []struct {
		addr string
		pipe bool
	}{
		{`\\.\pipe\engine.sock-0123456789abcdef`, true},
		{`\\.\PIPE\engine.sock-0123456789abcdef`, true},
		{`\\.\pipe\`, false},
		{`/run/user/1000/skein/engine/engine.sock`, false},
		{`C:\Users\someone\AppData\Local\skein\engine\engine.sock`, false},
		{`\\someone\share\engine.sock`, false},
		{``, false},
	}
	if len(cases) == 0 {
		t.Fatal("no case was read")
	}
	for _, tc := range cases {
		if got := IsPipe(tc.addr); got != tc.pipe {
			t.Errorf("IsPipe(%q) = %v, want %v", tc.addr, got, tc.pipe)
		}
	}
}
