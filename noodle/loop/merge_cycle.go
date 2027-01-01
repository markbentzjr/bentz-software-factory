package loop

import (
	"context"
	"time"

	"github.com/poteto/noodle/internal/ingest"
)

func (l *Loop) drainMergeResults(ctx context.Context) error {
	if err := l.retryBlockedMerges(ctx); err != nil {
		return err
	}
	if l.mergeQueue == nil {
		return nil
	}
	mergedAny := false
	for {
		results := l.mergeQueue.DrainResults()
		for _, result := range results {
			cook := result.Cook
			if cook == nil {
				continue
			}
			if result.Err != nil {
				if conflictErr := l.handleMergeConflict(cook, result.Err); conflictErr != nil {
					return conflictErr
				}
				continue
			}
			mergedAny = true
			// Emit V2 canonical merge completion on the main goroutine.
			if err := l.emitEventChecked(ingest.EventMergeCompleted, map[string]any{
				"order_id":    cook.orderID,
				"stage_index": cook.stageIndex,
			}); err != nil {
				return err
			}
			if err := l.advanceAndPersist(ctx, cook); err != nil {
				return err
			}
		}

		if l.mergeQueue.Pending() == 0 && l.mergeQueue.InFlight() == 0 {
			if mergedAny {
				l.pruneStaleWorktrees()
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(1 * time.Millisecond):
		}
	}
}

// retryBlockedMerges retries merges that were refused because the root
// checkout was dirty. Each blocked cook keeps its completed worktree and
// branch; a successful retry finishes the same merge lifecycle as a fresh
// merge result, and a still-dirty root simply re-parks the cook.
func (l *Loop) retryBlockedMerges(ctx context.Context) error {
	if len(l.cooks.blockedMerges) == 0 {
		return nil
	}
	blocked := l.cooks.blockedMerges
	l.cooks.blockedMerges = nil
	for _, cook := range blocked {
		if cook == nil {
			continue
		}
		if l.mergeQueue != nil {
			l.mergeQueue.Enqueue(MergeRequest{Cook: cook})
			continue
		}
		if err := l.mergeCookWorktree(ctx, cook); err != nil {
			if handleErr := l.handleMergeError(cook, err); handleErr != nil {
				return handleErr
			}
			continue
		}
		if err := l.emitEventChecked(ingest.EventMergeCompleted, map[string]any{
			"order_id":    cook.orderID,
			"stage_index": cook.stageIndex,
		}); err != nil {
			return err
		}
		if err := l.advanceAndPersist(ctx, cook); err != nil {
			return err
		}
	}
	return nil
}
