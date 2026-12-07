package engineclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// BackupTimeout is the longest a backup may take: the engine copies every
// database it holds before it answers, which no answer from memory does.
const BackupTimeout = 30 * time.Minute

var _ spec.EngineBackups = Client{}

// Held is the fleets the engine owns.
func (c Client) Held(ctx context.Context) (spec.EngineFleets, error) {
	var out spec.EngineFleets
	if err := c.call(ctx, http.MethodGet, spec.EngineFleetsPath, nil, &out); err != nil {
		return spec.EngineFleets{}, err
	}
	return out, contract(out.Contract)
}

// Last is each held database's newest backup in folder.
func (c Client) Last(ctx context.Context, folder string) ([]spec.DatabaseBackup, error) {
	var out spec.EngineBackedUp
	if err := c.call(ctx, http.MethodGet, spec.EngineBackupPath+"?folder="+url.QueryEscape(folder), nil, &out); err != nil {
		return nil, err
	}
	return out.Backups, contract(out.Contract)
}

// Backup asks the engine to back its databases up into folder, keeping the
// newest keep of each, and waits for it, up to BackupTimeout.
func (c Client) Backup(ctx context.Context, folder string, keep int) ([]spec.DatabaseBackup, error) {
	body, err := json.Marshal(spec.EngineBackup{Contract: spec.ContractVersion, Folder: folder, Keep: keep})
	if err != nil {
		return nil, err
	}
	slow := c
	slow.http = &http.Client{Transport: c.http.Transport, Timeout: BackupTimeout}
	var out spec.EngineBackedUp
	if err := slow.call(ctx, http.MethodPost, spec.EngineBackupPath, body, &out); err != nil {
		return nil, err
	}
	return out.Backups, contract(out.Contract)
}
