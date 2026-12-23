package contract

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Projects checks spec.ProjectRows: none at first; a project kept is read
// back by name with its roster and when it was registered; kept again under
// its name it replaces the row; forgetting says whether it was there; and a
// project the record would not keep, with no name or a roster that is not a
// full path, is ErrRefusedRow.
func Projects(t *testing.T, factory func(*testing.T) spec.ProjectRows) {
	t.Helper()
	p, ctx := factory(t), t.Context()
	at := time.Date(2026, 12, 9, 5, 0, 0, 0, time.UTC)
	home := t.TempDir()
	roster := func(folder string) string { return filepath.Join(home, folder, "skein.toml") }
	acme := spec.ProjectEntry{Name: fleet, File: roster(fleet), Registered: at}
	tidy := spec.ProjectEntry{Name: tidyName, File: roster(tidyName), Registered: at}
	read := func(want ...spec.ProjectEntry) {
		t.Helper()
		got, err := p.Projects(ctx)
		same := func(a, b spec.ProjectEntry) bool {
			return a.Name == b.Name && a.File == b.File && a.Registered.Equal(b.Registered)
		}
		if err != nil || !slices.EqualFunc(got, want, same) {
			t.Errorf("projects: %+v (%v), want %+v", got, err, want)
		}
	}
	read()
	for _, e := range []spec.ProjectEntry{tidy, acme} {
		if err := p.PutProject(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	read(acme, tidy)
	moved := spec.ProjectEntry{Name: tidyName, File: roster("elsewhere"), Registered: at.Add(time.Hour)}
	if err := p.PutProject(ctx, moved); err != nil {
		t.Fatal(err)
	}
	read(acme, moved)
	if gone, err := p.ForgetProject(ctx, "nobody"); err != nil || gone {
		t.Errorf("forgetting what was not there: %v, %v", gone, err)
	}
	if gone, err := p.ForgetProject(ctx, fleet); err != nil || !gone {
		t.Errorf("forgetting acme: %v, %v", gone, err)
	}
	read(moved)
	for _, bad := range []spec.ProjectEntry{{File: roster("x"), Registered: at}, {Name: "x", File: "skein.toml", Registered: at}} {
		if err := p.PutProject(ctx, bad); !errors.Is(err, spec.ErrRefusedRow) {
			t.Errorf("project %+v: %v, want ErrRefusedRow", bad, err)
		}
	}
	read(moved)
}

const tidyName = "tidy" // the second project of the registry's and the notices' cases

// Projects is spec.ProjectRows's.
func (k *Kept) Projects(context.Context) ([]spec.ProjectEntry, error) {
	if k.Down != nil {
		return nil, k.Down
	}
	return slices.Clone(k.projects), nil
}

// PutProject is spec.ProjectRows's.
func (k *Kept) PutProject(_ context.Context, e spec.ProjectEntry) error {
	if k.Down != nil {
		return k.Down
	}
	if e.Name == "" || !strings.HasPrefix(e.File, "/") {
		return spec.ErrRefusedRow
	}
	if i := slices.IndexFunc(k.projects, func(o spec.ProjectEntry) bool { return o.Name == e.Name }); i >= 0 {
		k.projects[i] = e
		return nil
	}
	k.projects = append(k.projects, e)
	slices.SortFunc(k.projects, func(a, b spec.ProjectEntry) int { return strings.Compare(a.Name, b.Name) })
	return nil
}

// ForgetProject is spec.ProjectRows's.
func (k *Kept) ForgetProject(_ context.Context, name string) (bool, error) {
	if k.Down != nil {
		return false, k.Down
	}
	n := len(k.projects)
	k.projects = slices.DeleteFunc(k.projects, func(o spec.ProjectEntry) bool { return o.Name == name })
	return len(k.projects) < n, nil
}
