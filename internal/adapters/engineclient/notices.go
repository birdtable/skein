package engineclient

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.Notices = Client{}

// AddNotice adds n in the fleet n.Project names, through its one writer:
// spec.ErrNoticeExists where a row has its key.
func (c Client) AddNotice(ctx context.Context, n spec.Notice) error {
	return c.write(ctx, spec.EngineNoticeAddPath, spec.EngineNotice{Contract: spec.ContractVersion, Notice: n})
}

// PutNotice writes n over the row with its key in the fleet n.Project
// names.
func (c Client) PutNotice(ctx context.Context, n spec.Notice) error {
	return c.write(ctx, spec.EngineNoticePutPath, spec.EngineNotice{Contract: spec.ContractVersion, Notice: n})
}

// OpenNotices is project's notice rows that are not closed, as the
// engine's database holds them: spec.ErrEngineDown where no engine
// answers, so a round tells nothing it can't remember telling.
func (c Client) OpenNotices(ctx context.Context, project string) ([]spec.Notice, error) {
	body, err := json.Marshal(spec.EngineNoticesAsk{Contract: spec.ContractVersion, Project: project})
	if err != nil {
		return nil, err
	}
	var out spec.EngineNotices
	if err := c.call(ctx, http.MethodPost, spec.EngineNoticesPath, body, &out); err != nil {
		return nil, err
	}
	return out.Notices, contract(out.Contract)
}
