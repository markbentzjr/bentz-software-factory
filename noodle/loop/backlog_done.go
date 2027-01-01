package loop

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/poteto/noodle/adapter"
	"github.com/poteto/noodle/internal/filex"
)

// pendingBacklogDoneFile records order IDs whose "backlog done" completion
// action failed, so every cycle can retry until the adapter succeeds.
type pendingBacklogDoneFile struct {
	OrderIDs []string `json:"order_ids"`
}

func (l *Loop) pendingBacklogDonePath() string {
	return filepath.Join(l.runtimeDir, "backlog-done-pending.json")
}

func (l *Loop) loadPendingBacklogDone() error {
	if l.pendingBacklogDoneLoaded {
		return nil
	}
	l.pendingBacklogDoneLoaded = true
	l.pendingBacklogDone = map[string]struct{}{}
	data, err := os.ReadFile(l.pendingBacklogDonePath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var payload pendingBacklogDoneFile
	if err := json.Unmarshal(data, &payload); err != nil {
		l.logger.Warn("pending backlog-done file unreadable; starting empty",
			"path", l.pendingBacklogDonePath(), "err", err)
		return nil
	}
	for _, id := range payload.OrderIDs {
		if id = strings.TrimSpace(id); id != "" {
			l.pendingBacklogDone[id] = struct{}{}
		}
	}
	return nil
}

func (l *Loop) persistPendingBacklogDone() error {
	ids := make([]string, 0, len(l.pendingBacklogDone))
	for id := range l.pendingBacklogDone {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	data, err := json.Marshal(pendingBacklogDoneFile{OrderIDs: ids})
	if err != nil {
		return err
	}
	return filex.WriteFileAtomic(l.pendingBacklogDonePath(), append(data, '\n'))
}

// runBacklogDone marks a completed order done through the backlog adapter.
// Adapter failures are recorded for retry on later cycles instead of failing
// the order-completion pipeline; a missing adapter is a permanent no-op.
func (l *Loop) runBacklogDone(ctx context.Context, orderID string) error {
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return nil
	}
	if err := l.loadPendingBacklogDone(); err != nil {
		return err
	}
	_, err := l.deps.Adapter.Run(ctx, "backlog", "done", adapter.RunOptions{Args: []string{orderID}})
	if err != nil && isMissingAdapter(err) {
		if _, pending := l.pendingBacklogDone[orderID]; pending {
			delete(l.pendingBacklogDone, orderID)
			return l.persistPendingBacklogDone()
		}
		return nil
	}
	if err != nil {
		l.pendingBacklogDone[orderID] = struct{}{}
		if persistErr := l.persistPendingBacklogDone(); persistErr != nil {
			return persistErr
		}
		l.logger.Warn("backlog done failed; will retry next cycle",
			"order", orderID, "err", err)
		return nil
	}
	if _, pending := l.pendingBacklogDone[orderID]; pending {
		delete(l.pendingBacklogDone, orderID)
		return l.persistPendingBacklogDone()
	}
	return nil
}

// retryPendingBacklogDone replays failed "backlog done" actions. Called once
// per maintenance pass and after startup reconciliation.
func (l *Loop) retryPendingBacklogDone(ctx context.Context) error {
	if err := l.loadPendingBacklogDone(); err != nil {
		return err
	}
	if len(l.pendingBacklogDone) == 0 {
		return nil
	}
	ids := make([]string, 0, len(l.pendingBacklogDone))
	for id := range l.pendingBacklogDone {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if _, err := l.deps.Adapter.Run(ctx, "backlog", "done", adapter.RunOptions{Args: []string{id}}); err != nil {
			if isMissingAdapter(err) {
				delete(l.pendingBacklogDone, id)
				continue
			}
			l.logger.Warn("backlog done retry failed", "order", id, "err", err)
			continue
		}
		delete(l.pendingBacklogDone, id)
		l.logger.Info("backlog done retry succeeded", "order", id)
	}
	return l.persistPendingBacklogDone()
}
