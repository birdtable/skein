package acceptance

import "testing"

func TestUp(t *testing.T) {
	run(t, "up")
}

func TestDown(t *testing.T) {
	t.Log("down")
}

func run(t *testing.T, cmd string) {
	t.Helper()
	_ = cmd
}
