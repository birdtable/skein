package door

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A facts call of a fleet whose database keeps no facts is refused, naming
// why, and one of a fleet the engine does not own is not found; neither
// answers an empty record.
//
// What it costs when this fails: a feeder takes a database that can't keep
// its files for one that holds none of them, and reads every transcript
// again on every process.
func TestAFactsCallOfAFleetThatKeepsNoneIsRefused(t *testing.T) {
	t.Parallel()
	h := Handler(&keeper{})
	id := `{"machine":"box","ino":1,"size":3,"head_len":0,"head_sum":"` + strings.Repeat("A", 43) + `="}`
	for _, c := range []struct {
		path, fleet string
		status      int
		says        string
	}{
		{spec.EngineFactsHeldPath, "acme", http.StatusInternalServerError, "keeps no facts"},
		{spec.EngineFactsPutPath, "acme", http.StatusInternalServerError, "keeps no facts"},
		{spec.EngineFactsHeldPath, "tidy", http.StatusNotFound, "not owned"},
		{spec.EngineFactsPutPath, "tidy", http.StatusNotFound, "not owned"},
	} {
		body := fmt.Sprintf(`{"contract":%d,"project":%q,"notes":[]}`, spec.ContractVersion, c.fleet)
		if c.path == spec.EngineFactsHeldPath {
			body = fmt.Sprintf(`{"contract":%d,"project":%q,"id":%s}`, spec.ContractVersion, c.fleet, id)
		}
		status, got := call(t, h, http.MethodPost, c.path, body)
		if status != c.status || !strings.Contains(got, c.says) {
			t.Errorf("%s of %s: %d %s, want %d saying %q", c.path, c.fleet, status, got, c.status, c.says)
		}
	}
}
