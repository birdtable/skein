package read

import "testing"

func TestRedactReadsTheTable(t *testing.T) {
	t.Parallel()
	src := []byte("[rules.redact]\ntools = [\"Bash\", \"Read\"]\nnotify_lead = false\npatterns = [{ name = \"acme-token\", expr = \"acme_[0-9a-f]+\" }]\n")
	got, finds, err := Redact(Project, "skein.toml", src)
	if err != nil || len(finds) != 0 {
		t.Fatalf("err %v, finds %v", err, finds)
	}
	if !got.Set || !got.ToolsSet || len(got.Tools) != 2 || got.NotifyLead || !got.NotifySet || len(got.Patterns) != 1 || got.Patterns[0].Name != "acme-token" {
		t.Errorf("got %+v", got)
	}
}

func TestRedactAbsentAndWrongShapes(t *testing.T) {
	t.Parallel()
	if got, finds, err := Redact(Project, "skein.toml", []byte("[rules.irreversible]\ntags = []\n")); err != nil || len(finds) != 0 || got.Set {
		t.Errorf("absent: %+v %v %v", got, finds, err)
	}
	_, finds, _ := Redact(Project, "skein.toml", []byte("[rules.redact]\ntools = \"Bash\"\nextra = 1\npatterns = [{ name = \"x\" }]\n"))
	if len(finds) != 3 {
		t.Errorf("want 3 findings (tools, extra, patterns), got %v", finds)
	}
	rs, finds, _ := Rules(Project, "skein.toml", []byte("[rules.redact]\ntools = [\"Bash\"]\n"))
	if len(rs) != 0 || len(finds) != 0 {
		t.Errorf("Rules read redact as a rule: %v %v", rs, finds)
	}
}
