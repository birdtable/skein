package schema

import "testing"

// v1 freezes the public schema at 1.0.0, written in the one form every
// artifact's stamp is read back by.
//
// What it costs when this fails: the constant every generator stamps from is
// not the version v1 promised, or not a version at all, and every artifact
// names it wrong the same way, so the agreement test can't see it.
func TestVersionIsOneZeroZero(t *testing.T) {
	t.Parallel()
	v, err := Parse(Version)
	if err != nil {
		t.Fatal(err)
	}
	if v != (Semver{1, 0, 0}) || v.String() != Version {
		t.Errorf("Version %q reads as %s, want 1.0.0", Version, v)
	}
	if c := Current(); c != v {
		t.Errorf("Current() is %s from its constants, and Version is %q: a release changes both", c, Version)
	}
}

// Parse takes major.minor.patch and nothing else, so a stamp written in
// another form is refused rather than read as some version.
func TestParseRefusesAnotherForm(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"", "1", "1.0", "1.0.0.0", "v1.0.0", "1.0.0-rc1", "01.0.0", "1.-1.0", "1..0", " 1.0.0", "1.0.+0"} {
		if v, err := Parse(s); err == nil {
			t.Errorf("Parse(%q) = %+v, want it refused", s, v)
		}
	}
	if v, err := Parse("12.3.40"); err != nil || v != (Semver{12, 3, 40}) {
		t.Errorf("Parse(12.3.40) = %+v, %v", v, err)
	}
}
