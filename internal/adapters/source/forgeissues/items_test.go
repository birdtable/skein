package forgeissues

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

func fixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/issues.json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func sha(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// TestItems holds the read: the fixture's three issues come back oldest
// first, each with its title's digest, the forge's state and its
// updatedAt as the version; the cursor after them returns none; and a
// listing that fails is unread, never an empty page.
func TestItems(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 10, 24, 7, 0, 0, 0, time.UTC)
	b := fixture(t)
	s := &Source{Repo: "acme/skein", Now: func() time.Time { return at },
		List: func(_ context.Context, repo string) ([]byte, error) {
			if repo != "acme/skein" {
				t.Errorf("listed %q", repo)
			}
			return b, nil
		}}
	got, next, err := s.Items("")
	if err != nil {
		t.Fatal(err)
	}
	want := []spec.WorkItem{
		{ExternalID: "acme/skein#12", TitleHash: sha("the hub's brief names example.com"), State: "OPEN", ExternalVersion: "2026-10-21T09:00:00Z", ReadAt: at},
		{ExternalID: "acme/skein#13", TitleHash: sha("acme's roster lists a kind twice"), State: "OPEN", ExternalVersion: "2026-10-22T10:30:00Z", ReadAt: at},
		{ExternalID: "acme/skein#14", TitleHash: sha("builder-2 stalls on a held note"), State: "CLOSED", ExternalVersion: "2026-10-23T08:15:00Z", ReadAt: at},
	}
	if len(got) != len(want) {
		t.Fatalf("%d items, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("item %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if next != "2026-10-23T08:15:00Z" {
		t.Errorf("cursor %q, want the latest updatedAt", next)
	}

	again, same, err := s.Items(next)
	if err != nil || len(again) != 0 || same != next {
		t.Errorf("a repeated cursor = %+v, %q, %v; want none and the same cursor", again, same, err)
	}
	mid, _, err := s.Items("2026-10-21T09:00:00Z")
	if err != nil || len(mid) != 2 || mid[0].ExternalID != "acme/skein#13" {
		t.Errorf("after #12's update = %+v, %v; want #13 and #14", mid, err)
	}

	down := &Source{Repo: "acme/skein", List: func(context.Context, string) ([]byte, error) { return nil, errors.New("gh: exit 1") }}
	items, kept, err := down.Items(next)
	if !errors.Is(err, spec.ErrUnread) || items != nil || kept != next {
		t.Errorf("a failed listing = %+v, %q, %v; want unread and the cursor given", items, kept, err)
	}
	torn := &Source{Repo: "acme/skein", List: func(context.Context, string) ([]byte, error) { return []byte("[{"), nil }}
	if _, _, err := torn.Items(""); !errors.Is(err, spec.ErrUnread) {
		t.Errorf("a listing that does not parse = %v, want unread", err)
	}
	if _, _, err := (&Source{Repo: "acme/skein"}).Items(""); !errors.Is(err, spec.ErrUnread) {
		t.Errorf("no reader = %v, want unread", err)
	}
}
