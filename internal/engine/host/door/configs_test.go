package door

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/configfake"
)

// configRows are a fleet's rows that keep configs too.
type configRows struct {
	*fleetRows
	*configfake.Configs
}

// configKeeper is a keeper whose fleets' rows keep configs.
type configKeeper struct {
	keeper
	rows configRows
}

func (k *configKeeper) Ledger(context.Context, string, bool) (Rows, error) { return k.rows, nil }

// An agent's config is taken with a deny list of 1,500 entries, past what a
// route for a name and a path takes, and is read back whole; a config past
// configMax is refused with its size, the limit and what to shorten.
//
// What it costs when this fails: an agent whose roster denies much can't be
// started at all, and the refusal does not say why or what to do.
func TestAConfigWithALongDenyListIsKept(t *testing.T) {
	t.Parallel()
	h := Handler(&configKeeper{rows: configRows{&fleetRows{}, &configfake.Configs{}}})
	put := func(entries int) string {
		deny := make([]string, entries)
		for i := range deny {
			deny[i] = fmt.Sprintf("Bash(acme deploy --environment production-%d *)", i)
		}
		body, err := json.Marshal(map[string]any{"deny": deny})
		if err != nil {
			t.Fatal(err)
		}
		m, err := json.Marshal(spec.ConfigOf(spec.ConfigRow{Project: "acme", Agent: "builder", Kind: spec.ConfigEffective, Key: "k1", Body: body, At: time.Unix(1, 0), Started: true}))
		if err != nil {
			t.Fatal(err)
		}
		return string(m)
	}
	long := put(1500)
	if len(long) <= maxBody {
		t.Fatalf("the config is %d bytes, not past maxBody's %d: the test proves nothing", len(long), maxBody)
	}
	if code, body := call(t, h, http.MethodPost, ConfigPutPath, long); code != http.StatusOK {
		t.Fatalf("a config of %d bytes: %d %s, want it kept", len(long), code, body)
	}
	code, body := call(t, h, http.MethodPost, ConfigReadPath, fmt.Sprintf(`{"contract":%d,"project":"acme","agent":"builder"}`, spec.DoorVersion))
	var got spec.EngineConfig
	if err := json.Unmarshal([]byte(body), &got); err != nil || code != http.StatusOK || !got.Found || strings.Count(string(got.Config.Body), "Bash(") != 1500 {
		t.Errorf("the config read back: %d, found %v, %d entries (%v), want all 1500", code, got.Found, strings.Count(string(got.Config.Body), "Bash("), err)
	}
	past := put(configMax / 40)
	code, body = call(t, h, http.MethodPost, ConfigPutPath, past)
	for _, want := range []string{"too large", strconv.Itoa(len(past)) + " bytes", strconv.Itoa(configMax) + " bytes", "deny and allow lists"} {
		if code != http.StatusBadRequest || !strings.Contains(body, want) {
			t.Errorf("a config of %d bytes: %d %s, want 400 saying %q", len(past), code, body, want)
		}
	}
}
