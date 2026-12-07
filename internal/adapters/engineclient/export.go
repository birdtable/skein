package engineclient

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ExportTimeout is the longest an export may take: the engine writes every
// table of the database and checks what it wrote before it answers, which
// no answer from memory does.
const ExportTimeout = 30 * time.Minute

var _ spec.EngineExports = Client{}

// Export asks the engine to export the database of the fleet it owns by
// fleet into a new folder name beside it, and waits for it, up to
// ExportTimeout: the folder and the tables its checked manifest counts.
func (c Client) Export(ctx context.Context, fleet, name string) (spec.EngineExported, error) {
	body, err := json.Marshal(spec.EngineExport{Contract: spec.ContractVersion, Project: fleet, Name: name})
	if err != nil {
		return spec.EngineExported{}, err
	}
	slow := c
	slow.http = &http.Client{Transport: c.http.Transport, Timeout: ExportTimeout}
	var out spec.EngineExported
	if err := slow.call(ctx, http.MethodPost, spec.EngineExportPath, body, &out); err != nil {
		return spec.EngineExported{}, err
	}
	return out, contract(out.Contract)
}
