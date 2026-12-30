package dispatcher

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type SyncResult struct {
	Type   string `json:"type,omitempty"`
	Branch string `json:"branch,omitempty"`
}

const (
	SyncResultTypeNone   = "none"
	SyncResultTypeBranch = "branch"
)

var syncResultWriteMu sync.Mutex

func readSyncResult(runtimeDir, sessionID string) (SyncResult, bool, error) {
	path := filepath.Join(runtimeDir, "sessions", sessionID, "spawn.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return SyncResult{}, false, nil
		}
		return SyncResult{}, false, fmt.Errorf("read spawn metadata: %w", err)
	}
	var payload struct {
		Sync *SyncResult `json:"sync"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return SyncResult{}, false, fmt.Errorf("parse spawn metadata: %w", err)
	}
	if payload.Sync == nil {
		return SyncResult{}, false, nil
	}
	result := SyncResult{
		Type:   strings.TrimSpace(payload.Sync.Type),
		Branch: strings.TrimSpace(payload.Sync.Branch),
	}
	if result.Type == "" && result.Branch == "" {
		return SyncResult{}, false, nil
	}
	return result, true, nil
}
