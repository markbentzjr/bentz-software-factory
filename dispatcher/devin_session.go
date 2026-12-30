package dispatcher

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/markbentzjr/noodle/acp"
	"github.com/markbentzjr/noodle/event"
	"github.com/markbentzjr/noodle/internal/stringx"
	"github.com/markbentzjr/noodle/parse"
)

const devinSetupTimeout = 90 * time.Second

type devinSession struct {
	sessionBase
	process    *ProcessHandle
	conn       *acp.Conn
	controller *devinController
	stream     *acpStreamMirror
	warnings   []string
	terminal   <-chan string

	shutdownOnce sync.Once
}

type devinSessionConfig struct {
	id            string
	process       *ProcessHandle
	conn          *acp.Conn
	controller    *devinController
	stream        *acpStreamMirror
	eventWriter   *event.EventWriter
	canonicalPath string
	stampedPath   string
	prompt        string
	warnings      []string
	terminal      <-chan string
	sink          SessionEventSink
}

func newDevinSession(cfg devinSessionConfig) *devinSession {
	return &devinSession{
		sessionBase: newSessionBase(sessionBaseConfig{
			id:            cfg.id,
			eventWriter:   cfg.eventWriter,
			stampedPath:   cfg.stampedPath,
			canonicalPath: cfg.canonicalPath,
			prompt:        cfg.prompt,
			sink:          cfg.sink,
		}),
		process:    cfg.process,
		conn:       cfg.conn,
		controller: cfg.controller,
		stream:     cfg.stream,
		warnings:   append([]string(nil), cfg.warnings...),
		terminal:   cfg.terminal,
	}
}

func (s *devinSession) start(ctx context.Context) {
	for _, warning := range s.warnings {
		s.publish(SessionEvent{Type: "warning", Message: warning, Timestamp: nowUTC()})
	}
	s.writeInitialHeartbeat()
	watchers := 2
	if s.terminal != nil {
		watchers++
	}
	if s.conn != nil {
		watchers++
	}
	s.wg.Add(watchers)

	if s.terminal != nil {
		go func() {
			defer s.wg.Done()
			select {
			case reason := <-s.terminal:
				if strings.TrimSpace(reason) != "" {
					s.publish(SessionEvent{Type: "error", Message: reason, Timestamp: nowUTC()})
				}
				s.finishAgent()
			case <-s.done:
			}
		}()
	}

	if s.conn != nil {
		go func() {
			defer s.wg.Done()
			select {
			case <-s.conn.Done():
				if err := s.conn.Err(); err != nil {
					s.publish(SessionEvent{Type: "error", Message: "devin acp transport lost: " + err.Error(), Timestamp: nowUTC()})
				}
				s.finishAgent()
			case <-s.done:
			}
		}()
	}

	go func() {
		defer s.wg.Done()
		defer s.closeStreamDone()
		defer s.stream.Close(io.EOF)
		interceptor := &canonicalLineInterceptor{onLine: func(line []byte) {
			s.consumeCanonicalLine(line, s.processHook)
		}}
		s.processStream(ctx, s.stream, interceptor)
		if dropped := s.stream.DroppedLines(); dropped > 0 {
			s.publish(SessionEvent{Type: "warning", Message: fmt.Sprintf("dropped %d devin observability line(s) because the stream consumer was slow", dropped), Timestamp: nowUTC()})
		}
	}()

	go func() {
		defer s.wg.Done()
		s.waitForExit(ctx)
	}()

	go s.closeEventsWhenDone()

}

func (s *devinSession) processHook(ce parse.CanonicalEvent) {
	s.observeCanonicalEvent(ce)
	eventType := string(ce.Type)
	if ce.Type == parse.EventError && ce.Terminal {
		eventType = "terminal_error"
	}
	if s.controller != nil && s.controller.NotifyEvent(eventType, ce.TurnSequence) {
		go s.finishAgent()
	}
}

func (s *devinSession) waitForExit(ctx context.Context) {
	select {
	case <-s.process.Done():
	case <-ctx.Done():
		go s.finishAgent()
		_ = s.process.ForceKill()
		<-s.process.Done()
	}

	exitCode, _ := s.process.ExitCode()
	s.resolveAndMarkDone(exitCode, ctx.Err() != nil)
}

func (s *devinSession) finishAgent() {
	s.shutdownOnce.Do(func() {
		go func() {
			select {
			case <-s.process.Done():
			case <-time.After(2 * time.Second):
				if s.conn != nil {
					_ = s.conn.Close()
				}
				_ = s.process.Terminate()
				select {
				case <-s.process.Done():
				case <-time.After(2 * time.Second):
					_ = s.process.ForceKill()
				}
			}
		}()
		if s.conn == nil {
			_ = s.process.Stdin().Close()
			return
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_, _ = s.conn.Call(ctx, "session/close", map[string]string{"sessionId": devinSessionID(s.controller)})
			cancel()
			_ = s.process.Stdin().Close()
		}()
	})
}

func (s *devinSession) Terminate() error {
	if s.conn != nil && s.controller != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = s.conn.Notify(ctx, "session/cancel", map[string]string{"sessionId": devinSessionID(s.controller)})
		cancel()
	}
	go s.finishAgent()
	return s.process.Terminate()
}

func (s *devinSession) ForceKill() error {
	if s.conn != nil {
		_ = s.conn.Close()
	}
	err := s.process.ForceKill()
	if err != nil {
		return err
	}
	s.markDone("killed")
	return nil
}

func (s *devinSession) Controller() AgentController {
	if s.controller != nil {
		return s.controller
	}
	return noopController{}
}

type devinPermissionAuditor struct {
	mu      sync.Mutex
	session *devinSession
	pending []string
}

func (a *devinPermissionAuditor) audit(message string) {
	a.mu.Lock()
	session := a.session
	if session == nil {
		a.pending = append(a.pending, message)
		a.mu.Unlock()
		return
	}
	a.mu.Unlock()
	session.publish(SessionEvent{Type: "action", Message: message, Timestamp: nowUTC()})
}

func (a *devinPermissionAuditor) attach(session *devinSession) {
	a.mu.Lock()
	a.session = session
	pending := append([]string(nil), a.pending...)
	a.pending = nil
	a.mu.Unlock()
	for _, message := range pending {
		session.publish(SessionEvent{Type: "action", Message: message, Timestamp: nowUTC()})
	}
}

func devinSessionID(controller *devinController) string {
	if controller == nil {
		return ""
	}
	return controller.sessionID
}

type devinStartup struct {
	process    *ProcessHandle
	conn       *acp.Conn
	controller *devinController
	stream     *acpStreamMirror
	warnings   []string
	terminal   <-chan string
	auditor    *devinPermissionAuditor
}

type devinMetadata struct {
	ACPSessionID    string `json:"acp_session_id,omitempty"`
	ProtocolVersion int    `json:"protocol_version,omitempty"`
	Cloud           bool   `json:"cloud"`
	RemoteSessionID string `json:"remote_session_id,omitempty"`
	OrgID           string `json:"org_id,omitempty"`
	URL             string `json:"url,omitempty"`
	Repository      string `json:"repository,omitempty"`
	BaseBranch      string `json:"base_branch,omitempty"`
	SyncBranch      string `json:"sync_branch,omitempty"`
}

func (d *ProcessDispatcher) startDevinSession(
	ctx context.Context,
	req DispatchRequest,
	composedPrompt string,
	sessionID string,
	sessionDir string,
	stderrPath string,
) (*devinStartup, error) {
	cmd, err := d.buildCmd(req, "")
	if err != nil {
		return nil, fmt.Errorf("build command: %w", err)
	}
	cmd.Dir = req.WorktreePath
	cmd.Env = append(buildDispatchEnv(req), "NOODLE_SESSION_ID="+sessionID)

	process, err := StartProcess(cmd)
	if err != nil {
		return nil, fmt.Errorf("start process: %w", err)
	}
	go drainToFile(process.Stderr(), stderrPath)

	tap, stream := newACPStdoutTap(process.Stdout())
	auditor := &devinPermissionAuditor{}
	terminal := make(chan string, 1)
	signalTerminal := func(reason string) {
		select {
		case terminal <- reason:
		default:
		}
	}
	conn := acp.NewConn(tap, process.Stdin(), acp.ConnOptions{
		RequestHandlers: map[string]acp.RequestHandler{
			"session/request_permission": newDevinPermissionHandler(auditor.audit),
		},
		NotificationHandler: func(method string, params json.RawMessage) {
			if reason := terminalReasonFromACPNotification(method, params); reason != "" {
				signalTerminal(reason)
			}
		},
	})

	cleanup := func() {
		_ = conn.Close()
		_ = process.ForceKill()
	}

	setupCtx, cancel := context.WithTimeout(ctx, devinSetupTimeout)
	defer cancel()
	initialize, err := conn.Initialize(setupCtx, 1)
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("initialize devin acp: %w", err)
	}
	if initialize.ProtocolVersion != 1 && initialize.ProtocolVersion != 2 {
		cleanup()
		return nil, fmt.Errorf("devin acp protocol version %d unsupported", initialize.ProtocolVersion)
	}

	var sessionResult struct {
		SessionID      string `json:"sessionId"`
		SessionIDSnake string `json:"session_id"`
	}
	rawSession, err := conn.Call(setupCtx, "session/new", map[string]any{
		"cwd":        req.WorktreePath,
		"mcpServers": []any{},
	})
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("create devin acp session: %w", err)
	}
	if err := json.Unmarshal(rawSession, &sessionResult); err != nil {
		cleanup()
		return nil, fmt.Errorf("decode devin acp session: %w", err)
	}
	acpSessionID := strings.TrimSpace(sessionResult.SessionID)
	if acpSessionID == "" {
		acpSessionID = strings.TrimSpace(sessionResult.SessionIDSnake)
	}
	if acpSessionID == "" {
		cleanup()
		return nil, fmt.Errorf("devin acp session id missing")
	}

	controller := newDevinControllerWithTerminal(conn, acpSessionID, initialize.ProtocolVersion, signalTerminal)
	warnings := configureDevinSession(setupCtx, conn, acpSessionID, req)
	if err := controller.startInitialPrompt(composedPrompt); err != nil {
		cleanup()
		return nil, err
	}

	startedAt := nowUTC()
	if err := WriteProcessMetadata(sessionDir, sessionID, process.PID(), startedAt); err != nil {
		cleanup()
		return nil, fmt.Errorf("write process metadata: %w", err)
	}
	if err := writeDispatchMetadata(d.runtimeDir, sessionID, req, startedAt); err != nil {
		cleanup()
		return nil, fmt.Errorf("write spawn metadata: %w", err)
	}
	if err := writeDevinMetadata(sessionDir, devinMetadata{
		ACPSessionID:    acpSessionID,
		ProtocolVersion: initialize.ProtocolVersion,
		Cloud:           false,
	}); err != nil {
		cleanup()
		return nil, fmt.Errorf("write devin metadata: %w", err)
	}

	startup := &devinStartup{
		process:    process,
		conn:       conn,
		controller: controller,
		stream:     stream,
		warnings:   warnings,
		terminal:   terminal,
		auditor:    auditor,
	}
	return startup, nil
}

func configureDevinSession(ctx context.Context, conn *acp.Conn, sessionID string, req DispatchRequest) []string {
	warnings := make([]string, 0, 2)
	setOption := func(configID, value string) error {
		_, err := conn.Call(ctx, "session/set_config_option", map[string]string{
			"sessionId": sessionID,
			"configId":  configID,
			"value":     value,
		})
		return err
	}
	if err := setOption("mode", "bypass"); err != nil {
		warnings = append(warnings, "devin permission mode could not be set to bypass: "+err.Error())
	}
	if level := strings.TrimSpace(req.ReasoningLevel); level != "" {
		if err := setOption("thought_level", level); err != nil {
			warnings = append(warnings, "devin thought level "+level+" could not be applied: "+err.Error())
		}
	}
	if req.MaxTurns > 0 {
		warnings = append(warnings, "devin provider does not enforce max_turns")
	}
	if req.BudgetCap > 0 {
		warnings = append(warnings, "devin provider does not enforce budget_cap")
	}
	return warnings
}

func writeDevinMetadata(sessionDir string, metadata devinMetadata) error {
	payload, err := json.Marshal(metadata)
	if err != nil {
		return fmt.Errorf("encode devin metadata: %w", err)
	}
	if err := os.WriteFile(filepath.Join(sessionDir, "devin.json"), payload, 0o644); err != nil {
		return fmt.Errorf("write devin metadata: %w", err)
	}
	return nil
}

func newDevinPermissionHandler(audit func(string)) acp.RequestHandler {
	return func(ctx context.Context, method string, params json.RawMessage) (any, error) {
		var request struct {
			Title       string `json:"title"`
			Description string `json:"description"`
			Options     []struct {
				OptionID string `json:"optionId"`
				ID       string `json:"id"`
				Kind     string `json:"kind"`
				Name     string `json:"name"`
			} `json:"options"`
		}
		if err := json.Unmarshal(params, &request); err != nil {
			return nil, &acp.Error{Code: -32602, Message: "invalid permission request"}
		}

		optionID := ""
		optionName := ""
		for _, preferAlways := range []bool{false, true} {
			for _, option := range request.Options {
				kind := stringx.Normalize(option.Kind)
				if (!preferAlways && kind == "allow_once") || (preferAlways && kind == "allow_always") {
					optionID = stringx.FirstNonEmpty(option.OptionID, option.ID)
					optionName = option.Name
					break
				}
			}
			if optionID != "" {
				break
			}
		}

		title := strings.TrimSpace(stringx.FirstNonEmpty(request.Title, request.Description, "permission request"))
		if optionID == "" {
			if audit != nil {
				audit("devin permission denied: " + title)
			}
			return map[string]any{"outcome": map[string]string{"outcome": "cancelled"}}, nil
		}
		if audit != nil {
			audit("devin permission auto-approved once: " + title + permissionOptionSuffix(optionName))
		}
		return map[string]any{"outcome": map[string]string{"outcome": "selected", "optionId": optionID}}, nil
	}
}

func terminalReasonFromACPNotification(method string, params json.RawMessage) string {
	if method != "session/update" {
		return ""
	}
	envelope, ok := acpJSONObject(params)
	if !ok {
		return ""
	}
	updateRaw, ok := envelope["update"]
	if !ok {
		updateRaw = params
	}
	update, ok := acpJSONObject(updateRaw)
	if !ok {
		return ""
	}
	kind := stringx.Normalize(acpJSONString(update, "sessionUpdate", "session_update", "type"))
	if kind != "state_update" {
		return ""
	}
	state := stringx.Normalize(acpJSONString(update, "state", "sessionState", "session_state"))
	reason := acpJSONString(update, "stopReason", "stop_reason", "reason")
	switch state {
	case "error", "failed", "failure":
		return stringx.FirstNonEmpty(reason, state)
	default:
		return ""
	}
}

func acpJSONObject(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		return nil, false
	}
	return object, true
}

func acpJSONString(object map[string]json.RawMessage, keys ...string) string {
	for _, key := range keys {
		raw, ok := object[key]
		if !ok {
			continue
		}
		var value string
		if err := json.Unmarshal(raw, &value); err == nil && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func permissionOptionSuffix(optionName string) string {
	if strings.TrimSpace(optionName) == "" {
		return ""
	}
	return " (" + strings.TrimSpace(optionName) + ")"
}

type acpStdoutTap struct {
	source io.Reader
	mirror *acpStreamMirror
	once   sync.Once
}

func newACPStdoutTap(source io.Reader) (*acpStdoutTap, *acpStreamMirror) {
	mirror := newACPStreamMirror()
	return &acpStdoutTap{source: source, mirror: mirror}, mirror
}

func (r *acpStdoutTap) Read(p []byte) (int, error) {
	n, err := r.source.Read(p)
	if n > 0 {
		r.mirror.Write(p[:n])
	}
	if err != nil {
		r.closeMirror(err)
	}
	return n, err
}

func (r *acpStdoutTap) Close() error {
	r.closeMirror(io.EOF)
	if closer, ok := r.source.(io.Closer); ok {
		return closer.Close()
	}
	return nil
}

func (r *acpStdoutTap) closeMirror(err error) {
	r.once.Do(func() {
		r.mirror.Close(err)
	})
}

type acpStreamMirror struct {
	mu           sync.Mutex
	cond         *sync.Cond
	lines        [][]byte
	bytes        int
	pending      []byte
	droppingLine bool
	droppedLines uint64
	maxBytes     int
	err          error
	closed       bool
}

func newACPStreamMirror() *acpStreamMirror {
	mirror := &acpStreamMirror{maxBytes: 8 << 20}
	mirror.cond = sync.NewCond(&mirror.mu)
	return mirror
}

func (m *acpStreamMirror) Write(chunk []byte) {
	if len(chunk) == 0 {
		return
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	for len(chunk) > 0 {
		newline := bytes.IndexByte(chunk, '\n')
		end := len(chunk)
		complete := newline >= 0
		if complete {
			end = newline + 1
		}
		part := chunk[:end]
		chunk = chunk[end:]

		if m.droppingLine {
			if complete {
				m.droppedLines++
				m.droppingLine = false
			}
			continue
		}
		if len(m.pending)+len(part) > m.maxBytes {
			m.pending = nil
			if complete {
				m.droppedLines++
			} else {
				m.droppingLine = true
			}
			continue
		}

		m.pending = append(m.pending, part...)
		if complete {
			m.enqueueLine(m.pending)
			m.pending = nil
		}
	}
	m.cond.Broadcast()
	m.mu.Unlock()
}

func (m *acpStreamMirror) enqueueLine(line []byte) {
	if len(line) == 0 {
		return
	}
	for len(m.lines) > 0 && m.bytes+len(line) > m.maxBytes {
		m.bytes -= len(m.lines[0])
		m.lines[0] = nil
		m.lines = m.lines[1:]
		m.droppedLines++
	}
	if len(line) > m.maxBytes || m.bytes+len(line) > m.maxBytes {
		m.droppedLines++
		return
	}
	m.lines = append(m.lines, line)
	m.bytes += len(line)
}

func (m *acpStreamMirror) Close(err error) {
	if err == nil {
		err = io.EOF
	}
	m.mu.Lock()
	if !m.closed {
		if len(m.pending) > 0 {
			m.enqueueLine(m.pending)
			m.pending = nil
		}
		if m.droppingLine {
			m.droppedLines++
			m.droppingLine = false
		}
		m.closed = true
		m.err = err
		m.cond.Broadcast()
	}
	m.mu.Unlock()
}

func (m *acpStreamMirror) DroppedLines() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.droppedLines
}

func (m *acpStreamMirror) Read(p []byte) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for len(m.lines) == 0 && !m.closed {
		m.cond.Wait()
	}
	if len(m.lines) == 0 {
		if errors.Is(m.err, io.EOF) {
			return 0, io.EOF
		}
		if m.err != nil {
			return 0, m.err
		}
		return 0, io.EOF
	}
	line := m.lines[0]
	n := copy(p, line)
	if n == len(line) {
		m.lines[0] = nil
		m.lines = m.lines[1:]
	} else {
		m.lines[0] = line[n:]
	}
	m.bytes -= n
	m.cond.Broadcast()
	return n, nil
}

var _ Session = (*devinSession)(nil)
