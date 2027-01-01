package loop

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/poteto/noodle/internal/filex"
	"github.com/poteto/noodle/internal/stringx"
)

func (l *Loop) controlPaths() (controlPath string, ackPath string, lockPath string) {
	return filepath.Join(l.runtimeDir, "control.ndjson"),
		filepath.Join(l.runtimeDir, "control-ack.ndjson"),
		filepath.Join(l.runtimeDir, "control.lock")
}

func (l *Loop) lastAppliedSeqPath() string {
	return filepath.Join(l.runtimeDir, "last-applied-seq")
}

func (l *Loop) hydrateProcessedCommands() error {
	_, ackPath, _ := l.controlPaths()
	file, err := os.Open(ackPath)
	if err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("open control ack file: %w", err)
		}
	} else {
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var ack ControlAck
			if err := json.Unmarshal([]byte(line), &ack); err != nil {
				continue
			}
			if strings.TrimSpace(ack.ID) != "" {
				l.cmds.processedIDs[ack.ID] = struct{}{}
			}
		}
		if err := scanner.Err(); err != nil {
			file.Close()
			return fmt.Errorf("scan control ack file: %w", err)
		}
		file.Close()
	}

	// Load last-applied sequence number.
	seqData, err := os.ReadFile(l.lastAppliedSeqPath())
	if err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("read last-applied-seq: %w", err)
		}
		return nil
	}
	seq, err := strconv.ParseUint(strings.TrimSpace(string(seqData)), 10, 64)
	if err != nil {
		// Corrupt file — start from zero.
		return nil
	}
	l.cmds.lastAppliedSeq = seq
	l.cmds.cmdSeqCounter = seq
	return nil
}

func (l *Loop) processControlCommands() error {
	controlPath, ackPath, lockPath := l.controlPaths()
	if err := os.MkdirAll(l.runtimeDir, 0o755); err != nil {
		return fmt.Errorf("create runtime directory: %w", err)
	}
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return fmt.Errorf("open control lock: %w", err)
	}
	defer lock.Close()

	if err := acquireFileLock(lock.Fd()); err != nil {
		return fmt.Errorf("lock control file: %w", err)
	}
	defer func() {
		_ = releaseFileLock(lock.Fd())
	}()

	data, err := os.ReadFile(controlPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read control file: %w", err)
	}

	acks := l.processControlLines(data)
	if l.TestControlAckBarrier != nil {
		l.TestControlAckBarrier()
	}
	if len(acks) > 0 {
		if err := appendAcks(ackPath, acks); err != nil {
			return err
		}
	}
	if err := os.WriteFile(controlPath, []byte{}, 0o644); err != nil {
		return fmt.Errorf("truncate control file: %w", err)
	}
	return nil
}

// processControlLines parses NDJSON command lines, deduplicates, and applies
// each command. Returns the accumulated acks.
func (l *Loop) processControlLines(data []byte) []ControlAck {
	lines := strings.Split(string(data), "\n")
	acks := make([]ControlAck, 0, len(lines))
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		ack := l.processControlLine(line)
		acks = append(acks, ack)
	}
	return acks
}

// processControlLine parses a single NDJSON line into a command, deduplicates,
// and applies it. Returns the ack for this command.
func (l *Loop) processControlLine(line string) ControlAck {
	var cmd ControlCommand
	if err := json.Unmarshal([]byte(line), &cmd); err != nil {
		failure := controlAckFailureForInvalidCommandJSON()
		return ControlAck{
			ID:      "",
			Action:  "unknown",
			Status:  "error",
			Message: "invalid command JSON",
			Failure: &failure,
			At:      l.deps.Now(),
		}
	}
	if cmd.ID == "" {
		cmd.ID = deterministicControlID(cmd)
	}

	// Assign a monotonic sequence number.
	l.cmds.cmdSeqCounter++
	seq := l.cmds.cmdSeqCounter

	// Skip commands already applied (ID-based dedup or sequence-based).
	if _, seen := l.cmds.processedIDs[cmd.ID]; seen {
		return ControlAck{ID: cmd.ID, Action: cmd.Action, Status: "ok", At: l.deps.Now()}
	}
	if seq <= l.cmds.lastAppliedSeq {
		l.cmds.processedIDs[cmd.ID] = struct{}{}
		return ControlAck{ID: cmd.ID, Action: cmd.Action, Status: "ok", At: l.deps.Now()}
	}

	ack := l.applyControlCommand(cmd)
	l.cmds.processedIDs[cmd.ID] = struct{}{}
	l.cmds.lastAppliedSeq = seq
	return ack
}

func deterministicControlID(cmd ControlCommand) string {
	normalized := cmd
	normalized.ID = ""
	if !normalized.At.IsZero() {
		normalized.At = normalized.At.UTC()
	}
	encoded, err := json.Marshal(normalized)
	if err != nil {
		// Fallback should still be deterministic for identical payloads.
		at := ""
		if !cmd.At.IsZero() {
			at = cmd.At.UTC().Format(time.RFC3339Nano)
		}
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s:%s:%s:%s:%s:%s",
			cmd.Action,
			cmd.OrderID,
			cmd.Name,
			cmd.Target,
			cmd.TaskKey,
			cmd.Prompt+":"+at,
		)))
		return "cmd-auto-" + hex.EncodeToString(sum[:8])
	}
	sum := sha256.Sum256(encoded)
	return "cmd-auto-" + hex.EncodeToString(sum[:8])
}

func appendAcks(path string, acks []ControlAck) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create ack parent directory: %w", err)
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("open ack file: %w", err)
	}
	defer file.Close()

	for _, ack := range acks {
		line, err := json.Marshal(ack)
		if err != nil {
			return fmt.Errorf("encode ack: %w", err)
		}
		if _, err := file.Write(append(line, '\n')); err != nil {
			return fmt.Errorf("append ack: %w", err)
		}
	}
	return nil
}

func (l *Loop) applyControlCommand(cmd ControlCommand) ControlAck {
	ack := ControlAck{ID: cmd.ID, Action: cmd.Action, Status: "ok", At: l.deps.Now()}
	err := l.dispatchControlCommand(cmd)
	if err != nil {
		ack.Status = "error"
		ack.Message = err.Error()
		if ack.Failure == nil {
			failure := controlAckFailureForCommand(cmd)
			ack.Failure = &failure
		}
		l.logger.Warn("control command failed", "action", cmd.Action, "message", ack.Message)
	} else {
		l.logger.Info("control command", "action", cmd.Action, "status", ack.Status)
	}
	return ack
}

func (l *Loop) dispatchControlCommand(cmd ControlCommand) error {
	switch stringx.Normalize(cmd.Action) {
	case "pause":
		return l.controlPause()
	case "resume":
		return l.controlResume()
	case "drain":
		return l.controlDrain()
	case "skip":
		return l.controlSkip(cmd.OrderID)
	case "kill":
		return l.controlKill(cmd.Name)
	case "steer":
		return l.controlSteer(cmd.Target, cmd.Prompt)
	case "merge":
		return l.controlMerge(cmd.OrderID)
	case "reject":
		return l.controlReject(cmd.OrderID)
	case "request-changes":
		return l.controlRequestChanges(cmd.OrderID, cmd.Prompt)
	case "mode":
		return l.controlMode(cmd.Value)
	case "enqueue":
		return l.controlEnqueue(cmd)
	case "stop-all":
		l.controlStopAll()
		return nil
	case "requeue":
		return l.controlRequeue(cmd.OrderID)
	case "edit-item":
		return l.controlEditItem(cmd)
	case "reorder":
		return l.controlReorder(cmd)
	case "stop":
		return l.controlStop(cmd.Name)
	case "set-max-concurrency":
		return l.controlSetMaxConcurrency(cmd.Value)
	case "set-model-assignment":
		return l.controlSetModelAssignment(cmd.Role, cmd.Model)
	case "advance":
		return l.controlAdvance(cmd.OrderID)
	case "add-stage":
		return l.controlAddStage(cmd)
	case "park-review":
		return l.controlParkReview(cmd.OrderID, cmd.Prompt)
	default:
		return fmt.Errorf("unsupported action")
	}
}

func (l *Loop) controlPause() error {
	l.setState(StatePaused)
	return nil
}

func (l *Loop) controlResume() error {
	l.setState(StateRunning)
	return nil
}

func (l *Loop) controlDrain() error {
	l.setState(StateDraining)
	return nil
}

func (l *Loop) controlKill(name string) error {
	return l.killCook(name)
}

func (l *Loop) controlSteer(target, prompt string) error {
	return l.steer(target, prompt)
}

func (l *Loop) controlStopAll() {
	cooks := make([]*cookHandle, 0, len(l.cooks.activeCooksByOrder))
	for _, cook := range l.cooks.activeCooksByOrder {
		cooks = append(cooks, cook)
	}
	for _, cook := range cooks {
		if err := l.forceKillCookWithPreservation(cook, cancellationCompletionWatcher); err != nil {
			sessionID := ""
			if cook != nil && cook.session != nil {
				sessionID = cook.session.ID()
			}
			l.logger.Warn("stop-all force kill failed", "session", sessionID, "error", err)
		}
	}
}

func (l *Loop) controlStop(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("stop target missing")
	}
	for _, cook := range l.cooks.activeCooksByOrder {
		if cook.worktreeName != name && cook.session.ID() != name {
			continue
		}
		controller := cook.session.Controller()
		if !controller.Steerable() {
			return l.controlStopKill(cook)
		}
		// Interrupt gracefully — the session stays alive.
		sessionID := cook.session.ID()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := controller.Interrupt(ctx); err != nil {
				l.logger.Warn("stop interrupt failed",
					"session", sessionID, "error", err)
			}
		}()
		return nil
	}
	return fmt.Errorf("session not found")
}

// controlStopKill is the fallback for non-steerable sessions: kill the process
// and leave its checkout intact for recovery.
func (l *Loop) controlStopKill(cook *cookHandle) error {
	return l.forceKillCookWithPreservation(cook, cancellationCompletionWatcher)
}

type cancellationCompletionPolicy int

const (
	// cancellationCompletionWatcher leaves the active handle in place so the
	// session watcher applies the normal cancelled-stage transition.
	cancellationCompletionWatcher cancellationCompletionPolicy = iota
	// cancellationCompletionSuppress detaches the cook after the kill for
	// steer, advance, and supersession paths that intentionally replace it.
	cancellationCompletionSuppress
)

// forceKillCookWithPreservation is the shared preserve-then-kill primitive.
// Cancellation mechanics are identical for all callers; only terminal
// completion ownership differs. User stop/kill paths leave the active handle
// for the session watcher, while superseding paths explicitly suppress that
// watcher result before replacing or advancing the stage.
func (l *Loop) forceKillCookWithPreservation(cook *cookHandle, completionPolicy cancellationCompletionPolicy) error {
	if cook == nil || cook.session == nil {
		return fmt.Errorf("force kill session missing")
	}
	if err := l.persistCancellationBaseline(cook); err != nil {
		return err
	}
	if err := cook.session.ForceKill(); err != nil {
		return fmt.Errorf("force kill session %q failed: %w", cook.session.ID(), err)
	}
	if err := l.finalizeCancellationPreservation(cook); err != nil {
		return err
	}
	if completionPolicy == cancellationCompletionWatcher {
		return nil
	}
	l.trackCookCompleted(cook, StageResult{
		SessionID:   cook.session.ID(),
		Status:      StageResultCancelled,
		CompletedAt: l.deps.Now(),
	})
	delete(l.cooks.activeCooksByOrder, cook.orderID)
	return nil
}

func (l *Loop) writeLastAppliedSeq() error {
	if l.cmds.lastAppliedSeq == 0 {
		return nil
	}
	data := []byte(strconv.FormatUint(l.cmds.lastAppliedSeq, 10) + "\n")
	return filex.WriteFileAtomic(l.lastAppliedSeqPath(), data)
}
