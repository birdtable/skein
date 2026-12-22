package read

import "testing"

// Claude 2.1.355 writes a record's procStart on Windows as a FILETIME, 100 ns
// intervals since 1601. It reads as the start text skein writes for that
// process, so the two name one start; a number of Linux's clock ticks and a
// text are kept as written.
func TestARecordsFiletimeStartReadsAsSkeinWritesIt(t *testing.T) {
	t.Parallel()
	for wrote, want := range map[string]string{
		"134423949300117706":       "Tue Dec 22 06:35:30 2026",
		"116444736000000000":       "Thu Jan  1 00:00:00 1970",
		"8812345":                  "8812345",
		"Tue Dec 22 06:35:30 2026": "Tue Dec 22 06:35:30 2026",
		"99999999999999999999":     "99999999999999999999",
		"":                         "",
	} {
		rd := Parse([]byte(`{"pid":41,"cwd":"C:\\acme\\agents\\builder-2","procStart":"` + wrote + `","pidDomain":"win32:box"}`))
		if rd.Err != nil || rd.Record.ProcStart != want {
			t.Errorf("procStart %q read as %q, %v; want %q", wrote, rd.Record.ProcStart, rd.Err, want)
		}
	}
}
