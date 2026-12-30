package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/markbentzjr/noodle/dispatcher"
)

// devinCloudRuntime adds API-backed remote session recovery to the base
// dispatcher runtime.
type devinCloudRuntime struct {
	*DispatcherRuntime
	dispatcher *dispatcher.DevinCloudDispatcher
}

// NewDevinCloudRuntime adapts a Devin Cloud dispatcher to the Runtime interface.
func NewDevinCloudRuntime(d *dispatcher.DevinCloudDispatcher, runtimeDir string, maxConcurrent int) Runtime {
	base := NewDispatcherRuntime("devin", d, runtimeDir)
	base.SetMaxConcurrent(maxConcurrent)
	return &devinCloudRuntime{
		DispatcherRuntime: base,
		dispatcher:        d,
	}
}

type recoveredDevinMetadata struct {
	Cloud           bool   `json:"cloud"`
	RemoteSessionID string `json:"remote_session_id"`
}

func (r *devinCloudRuntime) Recover(ctx context.Context) ([]RecoveredSession, error) {
	if r == nil || r.dispatcher == nil {
		return nil, fmt.Errorf("devin runtime dispatcher not configured")
	}
	sessionsDir := filepath.Join(r.runtimeDir, "sessions")
	if err := os.MkdirAll(sessionsDir, 0o755); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(sessionsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var recovered []RecoveredSession
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		sessionID := entry.Name()
		sessionDir := filepath.Join(sessionsDir, sessionID)
		if _, err := os.Stat(filepath.Join(sessionDir, dispatcher.SessionRecoveryCompleteFilename)); err == nil {
			continue
		}

		metadataPayload, err := os.ReadFile(filepath.Join(sessionDir, "devin.json"))
		if err != nil {
			continue
		}
		var metadata recoveredDevinMetadata
		if err := json.Unmarshal(metadataPayload, &metadata); err != nil {
			continue
		}
		remoteID := strings.TrimSpace(metadata.RemoteSessionID)
		if !metadata.Cloud || remoteID == "" {
			continue
		}

		session, err := r.dispatcher.Resume(ctx, sessionID)
		if err != nil {
			continue
		}
		recovered = append(recovered, RecoveredSession{
			OrderID:       ReadSessionTarget(filepath.Join(sessionDir, "prompt.txt")),
			SessionHandle: r.Adopt(session),
			RuntimeName:   r.name,
			Reason:        "live Devin Cloud session found",
		})
	}
	return recovered, nil
}
