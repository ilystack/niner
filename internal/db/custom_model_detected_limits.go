package db

import (
	"context"
	"encoding/json/jsontext"
	json "encoding/json/v2"

	"niner/proxy/internal/providers"
)

// SaveDetectedModelLimits keeps discovery separate from operator overrides.
// Compare against the original row so a concurrent edit always wins.
func (r *Repo) SaveDetectedModelLimits(ctx context.Context, cm *CustomModel, limits providers.ModelLimitEvidence) error {
	if cm.DetectedLimits != nil && *cm.DetectedLimits == limits {
		return nil
	}
	var row map[string]jsontext.Value
	if err := json.Unmarshal([]byte(cm.StoredJSON), &row); err != nil || row == nil {
		return err
	}
	b, err := json.Marshal(limits)
	if err != nil {
		return err
	}
	row["detectedLimits"] = b
	updated, err := json.Marshal(row)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `UPDATE kv SET value = ? WHERE scope = 'customModels' AND key = ? AND value = ?`,
		string(updated), cm.StorageKey, cm.StoredJSON)
	return err
}
