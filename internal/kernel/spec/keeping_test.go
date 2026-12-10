package spec

import (
	"errors"
	"testing"
	"time"
)

// A fleet's measures row carries when its kept world was read, and says
// so where none is kept, never a time of 0.
func TestMeasuresRowsSayWhenTheWorldWasKept(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)
	b := &KeepingBook{Measured: func(fleet string) (time.Time, error) {
		if fleet == "ops" {
			return time.Time{}, errors.New("nothing kept")
		}
		return at, nil
	}}
	b.Put(Keeping{Fleet: "skein", State: KeepingKept})
	b.Put(Keeping{Fleet: "ops", State: KeepingKept})
	rows := b.Measures()
	if len(rows) != 2 || rows[0].Name != "measures ops" || rows[0].Unread == "" || rows[0].LastAt != nil {
		t.Fatalf("ops has no world: %+v", rows)
	}
	if rows[1].Name != "measures skein" || rows[1].LastAt == nil || !rows[1].LastAt.Equal(at) || rows[1].Unread != "" {
		t.Fatalf("skein's world was kept at %v: %+v", at, rows[1])
	}
}
