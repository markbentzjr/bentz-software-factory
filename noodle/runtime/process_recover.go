package runtime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/poteto/noodle/dispatcher"
	"github.com/poteto/noodle/internal/procx"
)

type processRuntime struct {
	*DispatcherRuntime
}

// NewProcessRuntime adapts a process dispatcher to the Runtime interface with
// PID-based session recovery.
func NewProcessRuntime(d dispatcher.Dispatcher, runtimeDir string, maxConcurrent int) Runtime {
	r := NewDispatcherRuntime("process", d, runtimeDir)
	r.SetMaxConcurrent(maxConcurrent)
	return &processRuntime{DispatcherRuntime: r}
}

func (p *processRuntime) Recover(_ context.Context) ([]RecoveredSession, error) {
	sessionsDir := filepath.Join(p.runtimeDir, "sessions")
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

		pid, pidErr := procx.ReadPIDFile(filepath.Join(sessionDir, "process.json"))
		metaPath := filepath.Join(sessionDir, "meta.json")
		data, metaErr := os.ReadFile(metaPath)
		if os.IsNotExist(pidErr) {
			if metaErr == nil && strings.Contains(string(data), `"status":"running"`) {
				if err := markSessionExited(metaPath, data); err != nil {
					return nil, fmt.Errorf("mark session %s exited: %w", sessionID, err)
				}
			}
			continue
		}
		if pidErr != nil {
			continue
		}
		if os.IsNotExist(metaErr) {
			if err := procx.ForceKillProcessTree(pid); err != nil {
				return nil, fmt.Errorf("stop process tree for session %s without metadata: %w", sessionID, err)
			}
			continue
		}
		if metaErr != nil {
			continue
		}
		if !strings.Contains(string(data), `"status":"running"`) {
			continue
		}

		if !procx.IsPIDAlive(pid) {
			if err := procx.ForceKillProcessTree(pid); err != nil {
				return nil, fmt.Errorf("stop orphaned process tree for session %s: %w", sessionID, err)
			}
			if err := markSessionExited(metaPath, data); err != nil {
				return nil, fmt.Errorf("mark session %s exited: %w", sessionID, err)
			}
			continue
		}

		target := ReadSessionTarget(filepath.Join(sessionDir, "prompt.txt"))
		recovered = append(recovered, RecoveredSession{
			OrderID:       target,
			SessionHandle: &recoveredSessionHandle{id: sessionID, status: "running", pid: pid},
			RuntimeName:   p.name,
			Reason:        "live PID found",
		})
	}

	return recovered, nil
}

func markSessionExited(metaPath string, data []byte) error {
	updated := strings.Replace(string(data), `"status":"running"`, `"status":"exited"`, 1)
	if updated == string(data) {
		return nil
	}
	return os.WriteFile(metaPath, []byte(updated), 0o644)
}

type recoveredSessionHandle struct {
	id     string
	status string
	pid    int
}

func (s *recoveredSessionHandle) ID() string              { return s.id }
func (s *recoveredSessionHandle) Status() string          { return s.status }
func (s *recoveredSessionHandle) Outcome() SessionOutcome { return SessionOutcome{} }
func (s *recoveredSessionHandle) TotalCost() float64      { return 0 }
func (s *recoveredSessionHandle) Terminate() error        { return procx.TerminateProcessTree(s.pid) }
func (s *recoveredSessionHandle) ForceKill() error        { return procx.ForceKillProcessTree(s.pid) }
func (s *recoveredSessionHandle) VerdictPath() string     { return "" }
func (s *recoveredSessionHandle) Controller() AgentController {
	return dispatcher.NoopController()
}

func (s *recoveredSessionHandle) Done() <-chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

const scheduleOrderID = "schedule"

var (
	promptOrderRegexp    = regexp.MustCompile(`(?im)^\[order:([^\]]+)\]`)
	schedulePromptRegexp = regexp.MustCompile(`(?im)^\s*use skill\([^)]+\)\s+to refresh .+from \.noodle/mise\.json\.`)
)

// ReadSessionTarget extracts the order ID from a session's prompt file.
func ReadSessionTarget(promptPath string) string {
	data, err := os.ReadFile(promptPath)
	if err != nil {
		return ""
	}

	orderMatches := promptOrderRegexp.FindStringSubmatch(string(data))
	if len(orderMatches) == 2 {
		return strings.TrimSpace(orderMatches[1])
	}

	if schedulePromptRegexp.Match(data) {
		return scheduleOrderID
	}
	return ""
}
