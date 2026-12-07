package engineclient

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.EngineRestores = Client{}

// Restore asks the engine to restore the fleet name's database from backup,
// and waits for it, up to BackupTimeout.
func (c Client) Restore(ctx context.Context, name, backup string) (string, error) {
	body, err := json.Marshal(spec.EngineRestore{Contract: spec.ContractVersion, Name: name, Backup: backup})
	if err != nil {
		return "", err
	}
	slow := c
	slow.http = &http.Client{Transport: c.http.Transport, Timeout: BackupTimeout}
	var out spec.EngineRestored
	if err := slow.call(ctx, http.MethodPost, spec.EngineRestorePath, body, &out); err != nil {
		return "", err
	}
	return out.Kept, contract(out.Contract)
}
