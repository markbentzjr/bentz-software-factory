package dispatcher

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/markbentzjr/noodle/acp"
	"github.com/markbentzjr/noodle/parse"
)

func TestMain(m *testing.M) {
	if os.Getenv("NOODLE_TEST_IGNORE_STDIN") == "1" {
		for {
			time.Sleep(time.Hour)
		}
	}
	if os.Getenv("NOODLE_TEST_DEVIN_ACP") == "1" {
		os.Exit(runFakeDevinACPServer())
	}
	os.Exit(m.Run())
}

func runFakeDevinACPServer() int {
	reader := bufio.NewReader(os.Stdin)
	writer := bufio.NewWriter(os.Stdout)
	writeFrame := func(frame string) bool {
		if _, err := writer.WriteString(frame + "\n"); err != nil {
			return false
		}
		return writer.Flush() == nil
	}

	for {
		line, err := reader.ReadBytes('\n')
		if err != nil {
			return 0
		}
		var frame testRPCFrame
		if err := json.Unmarshal(bytes.TrimSpace(line), &frame); err != nil || len(frame.ID) == 0 {
			continue
		}
		id := string(frame.ID)
		switch frame.Method {
		case "initialize":
			if !writeFrame(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1,"agentCapabilities":{"systemPrompt":true},"agentInfo":{"name":"fake-devin","version":"test"}}}`, id)) {
				return 1
			}
		case "session/new":
			if !writeFrame(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"fake-acp-session"}}`, id)) {
				return 1
			}
		case "session/set_config_option":
			if !writeFrame(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{}}`, id)) {
				return 1
			}
		case "session/prompt":
			if !writeFrame(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"stopReason":"end_turn"}}`, id)) {
				return 1
			}
		case "session/close":
			if !writeFrame(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{}}`, id)) {
				return 1
			}
			return 0
		default:
			if !writeFrame(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":{"code":-32601,"message":"method not found"}}`, id)) {
				return 1
			}
		}
	}
}

type testRPCFrame struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

func readTestRPCFrame(t *testing.T, reader *bufio.Reader) testRPCFrame {
	t.Helper()
	line, err := reader.ReadBytes('\n')
	if err != nil {
		t.Fatalf("read rpc frame: %v", err)
	}
	var frame testRPCFrame
	if err := json.Unmarshal(line, &frame); err != nil {
		t.Fatalf("decode rpc frame %q: %v", line, err)
	}
	return frame
}

func writeTestRPCFrame(t *testing.T, conn io.Writer, frame string) {
	t.Helper()
	if _, err := conn.Write([]byte(frame + "\n")); err != nil {
		t.Fatalf("write rpc frame: %v", err)
	}
}

func newTestACPPipe(t *testing.T) (*acp.Conn, *bufio.Reader, io.WriteCloser) {
	t.Helper()
	clientIn, serverOut, err := os.Pipe()
	if err != nil {
		t.Fatalf("create server output pipe: %v", err)
	}
	serverIn, clientOut, err := os.Pipe()
	if err != nil {
		t.Fatalf("create server input pipe: %v", err)
	}
	conn := acp.NewConn(clientIn, clientOut, acp.ConnOptions{})
	t.Cleanup(func() {
		_ = serverOut.Close()
		_ = serverIn.Close()
		_ = conn.Close()
	})
	return conn, bufio.NewReader(serverIn), serverOut
}

func TestDevinPermissionHandlerAllowsOnce(t *testing.T) {
	audits := make([]string, 0, 1)
	handler := newDevinPermissionHandler(func(message string) {
		audits = append(audits, message)
	})
	result, err := handler(context.Background(), "session/request_permission", json.RawMessage(`{
		"title":"Run shell command",
		"options":[
			{"optionId":"reject","kind":"reject_once","name":"Reject"},
			{"optionId":"allow","kind":"allow_once","name":"Allow once"}
		]
	}`))
	if err != nil {
		t.Fatalf("handler: %v", err)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	if !strings.Contains(string(encoded), `"outcome":"selected"`) || !strings.Contains(string(encoded), `"optionId":"allow"`) {
		t.Fatalf("result = %s", encoded)
	}
	if len(audits) != 1 || !strings.Contains(audits[0], "auto-approved once") {
		t.Fatalf("audits = %#v", audits)
	}
}

func TestDevinPermissionHandlerCancelsWithoutAllowOption(t *testing.T) {
	handler := newDevinPermissionHandler(nil)
	result, err := handler(context.Background(), "session/request_permission", json.RawMessage(`{
		"title":"Run shell command",
		"options":[{"optionId":"reject","kind":"reject_once","name":"Reject"}]
	}`))
	if err != nil {
		t.Fatalf("handler: %v", err)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	if !strings.Contains(string(encoded), `"outcome":"cancelled"`) {
		t.Fatalf("result = %s", encoded)
	}
}

func TestACPStreamMirrorBuffersBeforeConsumerStarts(t *testing.T) {
	tap, mirror := newACPStdoutTap(bytes.NewBufferString("first\nsecond\n"))
	transportBytes, err := io.ReadAll(tap)
	if err != nil {
		t.Fatalf("read tap: %v", err)
	}
	if string(transportBytes) != "first\nsecond\n" {
		t.Fatalf("transport bytes = %q", transportBytes)
	}
	mirrored, err := io.ReadAll(mirror)
	if err != nil {
		t.Fatalf("read mirror: %v", err)
	}
	if string(mirrored) != "first\nsecond\n" {
		t.Fatalf("mirror bytes = %q", mirrored)
	}
}

func TestACPStreamMirrorCloseUnblocksReader(t *testing.T) {
	_, mirror := newACPStdoutTap(bytes.NewBuffer(nil))
	readResult := make(chan error, 1)
	go func() {
		_, err := mirror.Read(make([]byte, 1))
		readResult <- err
	}()
	mirror.Close(io.EOF)
	select {
	case err := <-readResult:
		if err != io.EOF {
			t.Fatalf("read error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("mirror reader did not unblock")
	}
}

func TestACPStreamMirrorDropsOldestCompleteLinesWithoutBlocking(t *testing.T) {
	lines := []string{"{\"n\":1}\n", "{\"n\":2}\n", "{\"n\":3}\n"}
	tap, mirror := newACPStdoutTap(strings.NewReader(strings.Join(lines, "")))
	mirror.maxBytes = len(lines[0])

	type readResult struct {
		bytes []byte
		err   error
	}
	transportResult := make(chan readResult, 1)
	go func() {
		payload, err := io.ReadAll(tap)
		transportResult <- readResult{bytes: payload, err: err}
	}()
	select {
	case result := <-transportResult:
		if result.err != nil {
			t.Fatalf("read tap: %v", result.err)
		}
		if string(result.bytes) != strings.Join(lines, "") {
			t.Fatalf("transport bytes = %q", result.bytes)
		}
	case <-time.After(time.Second):
		t.Fatal("mirror backpressured the transport reader")
	}

	mirrored, err := io.ReadAll(mirror)
	if err != nil {
		t.Fatalf("read mirror: %v", err)
	}
	if string(mirrored) != lines[2] {
		t.Fatalf("mirror bytes = %q, want only newest complete line %q", mirrored, lines[2])
	}
	if dropped := mirror.DroppedLines(); dropped != 2 {
		t.Fatalf("dropped lines = %d, want 2", dropped)
	}
}

func TestACPStreamMirrorDropsOversizedLineWithoutCorruptingNextLine(t *testing.T) {
	_, mirror := newACPStdoutTap(bytes.NewBuffer(nil))
	mirror.maxBytes = 8
	mirror.Write([]byte("123456789"))
	mirror.Write([]byte("abc\n{}\n"))
	mirror.Close(io.EOF)

	mirrored, err := io.ReadAll(mirror)
	if err != nil {
		t.Fatalf("read mirror: %v", err)
	}
	if string(mirrored) != "{}\n" {
		t.Fatalf("mirror bytes = %q, want intact following line", mirrored)
	}
	if dropped := mirror.DroppedLines(); dropped != 1 {
		t.Fatalf("dropped lines = %d, want 1", dropped)
	}
}

func TestDevinControllerQueuesPromptUntilV1TurnCompletes(t *testing.T) {
	conn, reader, serverWriter := newTestACPPipe(t)
	controller := newDevinController(conn, "acp-session", 1)

	if err := controller.startInitialPrompt("first prompt"); err != nil {
		t.Fatalf("start initial prompt: %v", err)
	}
	first := readTestRPCFrame(t, reader)
	if first.Method != "session/prompt" || !strings.Contains(string(first.Params), "first prompt") {
		t.Fatalf("first frame = %#v params %s", first, first.Params)
	}

	sendResult := make(chan error, 1)
	go func() {
		sendResult <- controller.SendMessage(context.Background(), "second prompt")
	}()
	waitForCondition(t, time.Second, func() bool {
		controller.mu.Lock()
		defer controller.mu.Unlock()
		return len(controller.queue) == 1 && controller.queue[0].text == "second prompt"
	})

	writeTestRPCFrame(t, serverWriter, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"stopReason":"end_turn"}}`, first.ID))
	controller.NotifyEvent("result", 1)
	second := readTestRPCFrame(t, reader)
	if second.Method != "session/prompt" || !strings.Contains(string(second.Params), "second prompt") {
		t.Fatalf("second frame = %#v params %s", second, second.Params)
	}
	select {
	case err := <-sendResult:
		if err != nil {
			t.Fatalf("SendMessage: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("SendMessage did not return")
	}
	writeTestRPCFrame(t, serverWriter, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"stopReason":"end_turn"}}`, second.ID))
}

func TestDevinControllerPreservesMultipleQueuedPrompts(t *testing.T) {
	conn, reader, serverWriter := newTestACPPipe(t)
	controller := newDevinController(conn, "acp-session", 1)

	if err := controller.startInitialPrompt("first prompt"); err != nil {
		t.Fatalf("start initial prompt: %v", err)
	}
	first := readTestRPCFrame(t, reader)

	results := make(chan error, 2)
	go func() { results <- controller.SendMessage(context.Background(), "second prompt") }()
	waitForCondition(t, time.Second, func() bool {
		controller.mu.Lock()
		defer controller.mu.Unlock()
		return len(controller.queue) == 1
	})
	go func() { results <- controller.SendMessage(context.Background(), "third prompt") }()
	waitForCondition(t, time.Second, func() bool {
		controller.mu.Lock()
		defer controller.mu.Unlock()
		return len(controller.queue) == 2
	})

	writeTestRPCFrame(t, serverWriter, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"stopReason":"end_turn"}}`, first.ID))
	controller.NotifyEvent("result", 1)
	second := readTestRPCFrame(t, reader)
	if !strings.Contains(string(second.Params), "second prompt") {
		t.Fatalf("second queued params = %s", second.Params)
	}

	writeTestRPCFrame(t, serverWriter, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"stopReason":"end_turn"}}`, second.ID))
	controller.NotifyEvent("result", 2)
	third := readTestRPCFrame(t, reader)
	if !strings.Contains(string(third.Params), "third prompt") {
		t.Fatalf("third queued params = %s", third.Params)
	}

	for i := 0; i < 2; i++ {
		select {
		case err := <-results:
			if err != nil {
				t.Fatalf("queued SendMessage: %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("queued SendMessage did not return")
		}
	}
	writeTestRPCFrame(t, serverWriter, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"stopReason":"end_turn"}}`, third.ID))
}

func TestDevinControllerInterruptSendsCancelNotification(t *testing.T) {
	conn, reader, serverWriter := newTestACPPipe(t)
	controller := newDevinController(conn, "acp-session", 2)

	if err := controller.startInitialPrompt("first prompt"); err != nil {
		t.Fatalf("start initial prompt: %v", err)
	}
	first := readTestRPCFrame(t, reader)
	writeTestRPCFrame(t, serverWriter, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"messageId":"message-1"}}`, first.ID))

	interruptResult := make(chan error, 1)
	go func() {
		interruptResult <- controller.Interrupt(context.Background())
	}()
	cancel := readTestRPCFrame(t, reader)
	if cancel.Method != "session/cancel" || !strings.Contains(string(cancel.Params), "acp-session") {
		t.Fatalf("cancel frame = %#v params %s", cancel, cancel.Params)
	}
	controller.NotifyEvent("cancelled", 1)
	select {
	case err := <-interruptResult:
		if err != nil {
			t.Fatalf("Interrupt: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Interrupt did not return")
	}
}

func TestDevinControllerSendMessageCancellationAfterDequeueReportsDelivery(t *testing.T) {
	clientNet, serverNet := net.Pipe()
	defer serverNet.Close()
	conn := acp.NewConn(clientNet, clientNet, acp.ConnOptions{WriteTimeout: time.Second})
	defer conn.Close()
	serverReader := bufio.NewReader(serverNet)
	controller := newDevinController(conn, "acp-session", 1)

	startResult := make(chan error, 1)
	go func() {
		startResult <- controller.startInitialPrompt("first prompt")
	}()
	_ = readTestRPCFrame(t, serverReader)
	select {
	case err := <-startResult:
		if err != nil {
			t.Fatalf("start initial prompt: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("initial prompt write did not finish")
	}

	sendCtx, cancelSend := context.WithCancel(context.Background())
	sendResult := make(chan error, 1)
	go func() {
		sendResult <- controller.SendMessage(sendCtx, "second prompt")
	}()
	waitForCondition(t, time.Second, func() bool {
		controller.mu.Lock()
		defer controller.mu.Unlock()
		return len(controller.queue) == 1
	})

	controller.NotifyEvent("result", 1)
	waitForCondition(t, time.Second, func() bool {
		controller.mu.Lock()
		defer controller.mu.Unlock()
		return len(controller.queue) == 0
	})
	cancelSend()

	second := readTestRPCFrame(t, serverReader)
	if second.Method != "session/prompt" || !strings.Contains(string(second.Params), "second prompt") {
		t.Fatalf("second frame = %#v params %s", second, second.Params)
	}
	select {
	case err := <-sendResult:
		if err != nil {
			t.Fatalf("SendMessage after dequeue = %v, want nil because the prompt was delivered", err)
		}
	case <-time.After(time.Second):
		t.Fatal("SendMessage did not return")
	}
}

func TestDevinControllerTerminalErrorClearsQueuedPrompts(t *testing.T) {
	conn, reader, _ := newTestACPPipe(t)
	controller := newDevinController(conn, "acp-session", 1)

	if err := controller.startInitialPrompt("first prompt"); err != nil {
		t.Fatalf("start initial prompt: %v", err)
	}
	_ = readTestRPCFrame(t, reader)

	sendResult := make(chan error, 1)
	go func() {
		sendResult <- controller.SendMessage(context.Background(), "second prompt")
	}()
	waitForCondition(t, time.Second, func() bool {
		controller.mu.Lock()
		defer controller.mu.Unlock()
		return len(controller.queue) == 1
	})

	if !controller.NotifyEvent("terminal_error", 0) {
		t.Fatal("terminal error did not close the controller")
	}
	select {
	case err := <-sendResult:
		if err == nil || !strings.Contains(err.Error(), "turn failed") {
			t.Fatalf("queued SendMessage error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("terminal error did not release queued SendMessage")
	}
	controller.mu.Lock()
	defer controller.mu.Unlock()
	if len(controller.queue) != 0 {
		t.Fatalf("queue length = %d, want 0", len(controller.queue))
	}
	if !controller.closing {
		t.Fatal("controller not marked closing")
	}
}

func TestDevinControllerPromptRPCErrorSignalsTerminal(t *testing.T) {
	conn, reader, serverWriter := newTestACPPipe(t)
	terminalReasons := make(chan string, 1)
	controller := newDevinControllerWithTerminal(conn, "acp-session", 1, func(reason string) {
		terminalReasons <- reason
	})

	if err := controller.startInitialPrompt("first prompt"); err != nil {
		t.Fatalf("start initial prompt: %v", err)
	}
	first := readTestRPCFrame(t, reader)
	writeTestRPCFrame(t, serverWriter, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":{"code":-32603,"message":"backend unavailable"}}`, first.ID))

	select {
	case reason := <-terminalReasons:
		if !strings.Contains(reason, "backend unavailable") {
			t.Fatalf("terminal reason = %q", reason)
		}
	case <-time.After(time.Second):
		t.Fatal("prompt RPC error did not signal terminal shutdown")
	}
}

func TestConfigureDevinSessionSetsBypassMode(t *testing.T) {
	conn, reader, serverWriter := newTestACPPipe(t)

	warningsResult := make(chan []string, 1)
	go func() {
		warningsResult <- configureDevinSession(context.Background(), conn, "acp-session", DispatchRequest{})
	}()
	frame := readTestRPCFrame(t, reader)
	if frame.Method != "session/set_config_option" {
		t.Fatalf("frame method = %q", frame.Method)
	}
	if !strings.Contains(string(frame.Params), `"configId":"mode"`) || !strings.Contains(string(frame.Params), `"value":"bypass"`) {
		t.Fatalf("config params = %s", frame.Params)
	}
	writeTestRPCFrame(t, serverWriter, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{}}`, frame.ID))
	select {
	case warnings := <-warningsResult:
		if len(warnings) != 0 {
			t.Fatalf("warnings = %#v", warnings)
		}
	case <-time.After(time.Second):
		t.Fatal("configureDevinSession did not return")
	}
}

func waitForCondition(t *testing.T, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition was not met before timeout")
}

func TestTerminalReasonFromACPNotification(t *testing.T) {
	tests := []struct {
		name   string
		params string
		want   string
	}{
		{
			name:   "idle end turn is not session terminal",
			params: `{"update":{"sessionUpdate":"state_update","state":"idle","stopReason":"end_turn"}}`,
			want:   "",
		},
		{
			name:   "idle cancelled is not session terminal",
			params: `{"update":{"sessionUpdate":"state_update","state":"idle","stopReason":"cancelled"}}`,
			want:   "",
		},
		{
			name:   "error state without reason",
			params: `{"update":{"sessionUpdate":"state_update","state":"error"}}`,
			want:   "error",
		},
		{
			name:   "idle without stop reason ignored",
			params: `{"update":{"sessionUpdate":"state_update","state":"idle"}}`,
			want:   "",
		},
		{
			name:   "running ignored",
			params: `{"update":{"sessionUpdate":"state_update","state":"running"}}`,
			want:   "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := terminalReasonFromACPNotification("session/update", json.RawMessage(tt.params))
			if got != tt.want {
				t.Fatalf("terminal reason = %q, want %q", got, tt.want)
			}
		})
	}
	if got := terminalReasonFromACPNotification("other/method", json.RawMessage(`{}`)); got != "" {
		t.Fatalf("non-session update terminal reason = %q", got)
	}
}

func TestDevinPermissionAuditorBuffersUntilSessionAttached(t *testing.T) {
	auditor := &devinPermissionAuditor{}
	auditor.audit("early audit")
	auditor.mu.Lock()
	pending := len(auditor.pending)
	auditor.mu.Unlock()
	if pending != 1 {
		t.Fatalf("pending audits = %d", pending)
	}

	session := &devinSession{sessionBase: newSessionBase(sessionBaseConfig{id: "test"})}
	auditor.attach(session)
	select {
	case event := <-session.Events():
		if event.Message != "early audit" {
			t.Fatalf("event message = %q", event.Message)
		}
	case <-time.After(time.Second):
		t.Fatal("buffered audit was not published")
	}
}

func TestDevinControllerIgnoresStaleCompletionForCurrentTurn(t *testing.T) {
	conn, reader, _ := newTestACPPipe(t)
	controller := newDevinController(conn, "acp-session", 1)

	if err := controller.startInitialPrompt("first prompt"); err != nil {
		t.Fatalf("start initial prompt: %v", err)
	}
	_ = readTestRPCFrame(t, reader)

	sendResult := make(chan error, 1)
	go func() {
		sendResult <- controller.SendMessage(context.Background(), "second prompt")
	}()
	waitForCondition(t, time.Second, func() bool {
		controller.mu.Lock()
		defer controller.mu.Unlock()
		return len(controller.queue) == 1
	})
	controller.NotifyEvent("result", 1)
	_ = readTestRPCFrame(t, reader)
	select {
	case err := <-sendResult:
		if err != nil {
			t.Fatalf("SendMessage: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("SendMessage did not return")
	}

	if shouldClose := controller.NotifyEvent("result", 1); shouldClose {
		t.Fatal("stale completion closed the replacement turn")
	}
	controller.mu.Lock()
	closing := controller.closing
	state := controller.state
	controller.mu.Unlock()
	if closing || state != turnActive {
		t.Fatalf("state after stale completion = %d closing %v, want active", state, closing)
	}
	if shouldClose := controller.NotifyEvent("result", 2); !shouldClose {
		t.Fatal("current completion did not close the turn")
	}
}

func TestDevinControllerNormalCompletionClosesSession(t *testing.T) {
	conn, reader, _ := newTestACPPipe(t)
	controller := newDevinController(conn, "acp-session", 1)

	if err := controller.startInitialPrompt("first prompt"); err != nil {
		t.Fatalf("start initial prompt: %v", err)
	}
	_ = readTestRPCFrame(t, reader)
	if shouldClose := controller.NotifyEvent("result", 1); !shouldClose {
		t.Fatal("normal completion should request session close")
	}
	if err := controller.SendMessage(context.Background(), "too late"); err != acp.ErrClosed {
		t.Fatalf("SendMessage after close decision = %v, want %v", err, acp.ErrClosed)
	}
}

func TestDevinControllerInterruptedTurnAcceptsReplacementPrompt(t *testing.T) {
	conn, reader, _ := newTestACPPipe(t)
	controller := newDevinController(conn, "acp-session", 1)

	if err := controller.startInitialPrompt("first prompt"); err != nil {
		t.Fatalf("start initial prompt: %v", err)
	}
	_ = readTestRPCFrame(t, reader)

	interruptResult := make(chan error, 1)
	go func() {
		interruptResult <- controller.Interrupt(context.Background())
	}()
	cancel := readTestRPCFrame(t, reader)
	if cancel.Method != "session/cancel" {
		t.Fatalf("cancel frame method = %q", cancel.Method)
	}
	if shouldClose := controller.NotifyEvent("cancelled", 1); shouldClose {
		t.Fatal("cancelled turn should not close the session")
	}
	select {
	case err := <-interruptResult:
		if err != nil {
			t.Fatalf("Interrupt: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Interrupt did not return")
	}

	if err := controller.SendMessage(context.Background(), "replacement prompt"); err != nil {
		t.Fatalf("SendMessage after interrupt: %v", err)
	}
	replacement := readTestRPCFrame(t, reader)
	if replacement.Method != "session/prompt" || !strings.Contains(string(replacement.Params), "replacement prompt") {
		t.Fatalf("replacement frame = %#v params %s", replacement, replacement.Params)
	}
}

func TestDevinControllerUnsolicitedCancellationAcceptsReplacementPrompt(t *testing.T) {
	conn, reader, _ := newTestACPPipe(t)
	controller := newDevinController(conn, "acp-session", 1)

	if err := controller.startInitialPrompt("first prompt"); err != nil {
		t.Fatalf("start initial prompt: %v", err)
	}
	_ = readTestRPCFrame(t, reader)

	if shouldClose := controller.NotifyEvent("cancelled", 1); shouldClose {
		t.Fatal("cancelled turn should not close the session")
	}
	if err := controller.SendMessage(context.Background(), "replacement prompt"); err != nil {
		t.Fatalf("SendMessage after cancellation: %v", err)
	}
	replacement := readTestRPCFrame(t, reader)
	if replacement.Method != "session/prompt" || !strings.Contains(string(replacement.Params), "replacement prompt") {
		t.Fatalf("replacement frame = %#v params %s", replacement, replacement.Params)
	}
}

func TestDevinControllerTerminalErrorClosesInterruptedSession(t *testing.T) {
	conn, reader, _ := newTestACPPipe(t)
	controller := newDevinController(conn, "acp-session", 1)

	if err := controller.startInitialPrompt("first prompt"); err != nil {
		t.Fatalf("start initial prompt: %v", err)
	}
	_ = readTestRPCFrame(t, reader)
	if shouldClose := controller.NotifyEvent("cancelled", 1); shouldClose {
		t.Fatal("cancelled turn should not close the session")
	}
	if shouldClose := controller.NotifyEvent("terminal_error", 0); !shouldClose {
		t.Fatal("terminal error should close an interrupted session")
	}
}

func TestDevinControllerInterruptWriteFailureIsBounded(t *testing.T) {
	clientNet, serverNet := net.Pipe()
	defer serverNet.Close()
	conn := acp.NewConn(clientNet, clientNet, acp.ConnOptions{WriteTimeout: 30 * time.Millisecond})
	defer conn.Close()
	controller := newDevinController(conn, "acp-session", 1)
	controller.mu.Lock()
	controller.state = turnActive
	controller.turnDone = make(chan struct{})
	controller.mu.Unlock()

	started := time.Now()
	err := controller.Interrupt(context.Background())
	if err == nil || !strings.Contains(err.Error(), "write devin cancel") {
		t.Fatalf("Interrupt error = %v", err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("interrupt write took %s", elapsed)
	}
}

func TestDevinFinishAgentEscalatesWhenChildStopsReadingStdin(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("locate test executable: %v", err)
	}
	cmd := exec.Command(executable)
	cmd.Env = append(os.Environ(), "NOODLE_TEST_IGNORE_STDIN=1")
	process, err := StartProcess(cmd)
	if err != nil {
		t.Fatalf("start ignoring child: %v", err)
	}
	defer process.ForceKill()

	conn := acp.NewConn(process.Stdout(), process.Stdin(), acp.ConnOptions{WriteTimeout: time.Hour})
	session := &devinSession{
		process:    process,
		conn:       conn,
		controller: newDevinController(conn, "acp-session", 1),
	}

	finished := make(chan struct{})
	go func() {
		session.finishAgent()
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("finishAgent blocked on session close")
	}

	select {
	case <-process.Done():
	case <-time.After(6 * time.Second):
		t.Fatal("child was not terminated after it stopped reading stdin")
	}
}

func installFakeDevinACPBinary(t *testing.T) string {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("locate test executable: %v", err)
	}
	payload, err := os.ReadFile(executable)
	if err != nil {
		t.Fatalf("read test executable: %v", err)
	}
	name := "devin"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, payload, 0o755); err != nil {
		t.Fatalf("install fake devin binary: %v", err)
	}
	return dir
}

func TestDevinACPDispatchHandshakeEndToEnd(t *testing.T) {
	t.Setenv("NOODLE_TEST_DEVIN_ACP", "1")
	worktreePath := setupLinkedDevinCloudWorktree(t)
	runtimeDir := filepath.Join(t.TempDir(), ".noodle")
	dispatcher := NewProcessDispatcher(ProcessDispatcherConfig{
		ProjectDir:  worktreePath,
		RuntimeDir:  runtimeDir,
		RuntimeKind: "process",
		ProviderConfigs: ProviderConfigs{
			Devin: ProviderConfig{Path: installFakeDevinACPBinary(t)},
		},
	})

	session, err := dispatcher.Dispatch(context.Background(), DispatchRequest{
		Name:         "devin-acp-test",
		Prompt:       "Reply with a completion.",
		Provider:     "devin",
		Model:        "swe-2-1-medium",
		WorktreePath: worktreePath,
		Title:        "Devin ACP test",
		Runtime:      "process",
	})
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}

	select {
	case <-session.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("devin ACP session did not finish")
	}
	if outcome := session.Outcome(); outcome.Status != StatusCompleted {
		t.Fatalf("outcome = %#v, want completed", outcome)
	}

	payload, err := os.ReadFile(filepath.Join(runtimeDir, "sessions", session.ID(), "canonical.ndjson"))
	if err != nil {
		t.Fatalf("read canonical events: %v", err)
	}
	seenInit := false
	seenResult := false
	for _, line := range strings.Split(string(payload), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var canonical parse.CanonicalEvent
		if err := json.Unmarshal([]byte(line), &canonical); err != nil {
			t.Fatalf("parse canonical line %q: %v", line, err)
		}
		seenInit = seenInit || canonical.Type == parse.EventInit
		seenResult = seenResult || canonical.Type == parse.EventResult
	}
	if !seenInit || !seenResult {
		t.Fatalf("canonical events missing init/result: %s", payload)
	}
}
