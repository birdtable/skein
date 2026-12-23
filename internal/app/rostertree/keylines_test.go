package rostertree

import "testing"

// An unknown key is told with its file, its line and its whole path, an
// inline table's included: refused
// in the security class, warned elsewhere.
func TestAnUnknownKeyIsToldWithItsLine(t *testing.T) {
	t.Parallel()
	head := "fleet = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n# moddel = 1\n[agents]\nhub = { kind = \"b\", repo = \"acme/x\",\n  "
	f, err := ParseRoster("skein.toml", []byte(head+"moddel = \"opus\" }\n"))
	if err != nil || len(f.Unknown()) != 1 || f.Unknown()[0].Line != 8 || f.Unknown()[0].Msg != "agents.hub.moddel is not a key skein knows (expected a key of [agents.hub])" {
		t.Errorf("warned: %v %+v", err, f)
	}
	_, err = ParseRoster("skein.toml", []byte(head+"scop = [\"x\"] }\n"))
	if err == nil || err.Error() != "skein.toml:8: agents.hub.scop is not a key skein knows (expected a key of [agents.hub])" {
		t.Errorf("refused: %v", err)
	}
}

// A value of the wrong type is told with its key and the type it wants,
// never the Go type or field that holds it, which means nothing to the
// person who wrote the file.
func TestAWrongTypeNamesTheKeyNotTheGoField(t *testing.T) {
	t.Parallel()
	_, err := ParseRoster("skein.toml", []byte("fleet = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = \"two\"\n"))
	if err == nil || err.Error() != "skein.toml:4: cap is a string here, an integer was expected" {
		t.Errorf("refused: %v", err)
	}
}
