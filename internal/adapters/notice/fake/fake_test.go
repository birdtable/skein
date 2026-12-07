package fake

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// Rounds racing to add one ask's row add it once, as the database's primary
// key does; Put is refused for a row that is not there, and Open leaves out
// closed rows and other projects'.
//
// What it costs when this fails: the fake lets a second row through that
// the database would refuse, and the decision's once is proved on nothing.
// The fake keeps the contract the fleet's database keeps.
func TestTheFakeKeepsTheNoticesContract(t *testing.T) {
	t.Parallel()
	contract.Notices(t, func(*testing.T) spec.Notices { return New() })
}

func TestOneRowPerKeyUnderRacingAdds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := New()
	n := spec.Notice{Project: "acme", Ask: "builder-2|waiting", Step: 1, Channel: "push", State: spec.NoticeHeld}
	var wg sync.WaitGroup
	var mu sync.Mutex
	added, refused := 0, 0
	for range 8 {
		wg.Go(func() {
			err := s.AddNotice(ctx, n)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				added++
			case errors.Is(err, spec.ErrNoticeExists):
				refused++
			}
		})
	}
	wg.Wait()
	if added != 1 || refused != 7 {
		t.Fatalf("added %d, refused %d", added, refused)
	}
	if err := s.PutNotice(ctx, spec.Notice{Project: "acme", Ask: "other", Step: 1, Channel: "push"}); err == nil {
		t.Error("Put of a row that is not there was taken")
	}
	if err := s.AddNotice(ctx, spec.Notice{Project: "tidy", Ask: n.Ask, Step: 1, Channel: "push"}); err != nil {
		t.Fatal(err)
	}
	n.State = spec.NoticeClosed
	if err := s.PutNotice(ctx, n); err != nil {
		t.Fatal(err)
	}
	if open, _ := s.OpenNotices(ctx, "acme"); len(open) != 0 {
		t.Errorf("open: %+v", open)
	}
	if all := s.All(); len(all) != 2 || all[0].Project != "acme" {
		t.Errorf("all: %+v", all)
	}
}
