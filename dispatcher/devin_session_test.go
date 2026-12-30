package dispatcher

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/poteto/noodle/acp"
)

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
		_ = conn.Close()
		_ = serverIn.Close()
		_ = serverOut.Close()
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
		return controller.pendingPrompt == "second prompt"
	})

	writeTestRPCFrame(t, serverWriter, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"stopReason":"end_turn"}}`, first.ID))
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
	controller.NotifyEvent("complete")
	select {
	case err := <-interruptResult:
		if err != nil {
			t.Fatalf("Interrupt: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Interrupt did not return")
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
