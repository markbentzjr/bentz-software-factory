package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

func readWireMessage(t *testing.T, reader *bufio.Reader) wireMessage {
	t.Helper()
	line, err := reader.ReadBytes('\n')
	if err != nil {
		t.Fatalf("read server message: %v", err)
	}
	var message wireMessage
	if err := json.Unmarshal(line, &message); err != nil {
		t.Fatalf("decode server message %q: %v", line, err)
	}
	return message
}

func writeRawFrame(t *testing.T, conn net.Conn, frame string) {
	t.Helper()
	payload := []byte(frame + "\n")
	for len(payload) > 0 {
		n, err := conn.Write(payload)
		if err != nil {
			t.Fatalf("write frame: %v", err)
		}
		if n == 0 {
			t.Fatalf("write frame: %v", io.ErrShortWrite)
		}
		payload = payload[n:]
	}
}

func newPipeConn(t *testing.T, opts ConnOptions, server func(net.Conn, *bufio.Reader)) *Conn {
	t.Helper()
	clientNet, serverNet := net.Pipe()
	conn := NewConn(clientNet, clientNet, opts)
	go server(serverNet, bufio.NewReader(serverNet))
	t.Cleanup(func() {
		_ = conn.Close()
		_ = serverNet.Close()
	})
	return conn
}

func TestConnCallRoundTrip(t *testing.T) {
	conn := newPipeConn(t, ConnOptions{}, func(server net.Conn, reader *bufio.Reader) {
		defer server.Close()
		message := readWireMessage(t, reader)
		if message.Method != "test/method" {
			t.Errorf("method = %q", message.Method)
		}
		writeRawFrame(t, server, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"ok":true}}`, message.ID))
	})

	result, err := conn.Call(context.Background(), "test/method", map[string]string{"x": "y"})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	var decoded struct {
		OK bool `json:"ok"`
	}
	if err := json.Unmarshal(result, &decoded); err != nil || !decoded.OK {
		t.Fatalf("result = %s, decode err %v", result, err)
	}
}

func TestConnStartCallIsAsynchronous(t *testing.T) {
	release := make(chan struct{})
	conn := newPipeConn(t, ConnOptions{}, func(server net.Conn, reader *bufio.Reader) {
		defer server.Close()
		message := readWireMessage(t, reader)
		<-release
		writeRawFrame(t, server, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"done":true}}`, message.ID))
	})

	call, err := conn.StartCall(context.Background(), "test/async", nil)
	if err != nil {
		t.Fatalf("StartCall: %v", err)
	}
	select {
	case <-call.done:
		t.Fatal("call completed before server response")
	default:
	}
	close(release)
	result, err := call.Await(context.Background())
	if err != nil {
		t.Fatalf("Await: %v", err)
	}
	if !strings.Contains(string(result), `"done":true`) {
		t.Fatalf("result = %s", result)
	}
}

func TestConnCallCancellationUnregistersPendingCall(t *testing.T) {
	conn := newPipeConn(t, ConnOptions{}, func(server net.Conn, reader *bufio.Reader) {
		defer server.Close()
		_, _ = reader.ReadBytes('\n')
		select {}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := conn.Call(ctx, "test/no-response", nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Call error = %v", err)
	}
	conn.pendingMu.Lock()
	pendingCount := len(conn.pending)
	conn.pendingMu.Unlock()
	if pendingCount != 0 {
		t.Fatalf("pending count = %d", pendingCount)
	}
}

func TestConnReceivesNotification(t *testing.T) {
	notifications := make(chan wireMessage, 1)
	conn := newPipeConn(t, ConnOptions{NotificationHandler: func(method string, params json.RawMessage) {
		notifications <- wireMessage{Method: method, Params: params}
	}}, func(server net.Conn, reader *bufio.Reader) {
		defer server.Close()
		writeRawFrame(t, server, `{"jsonrpc":"2.0","method":"session/update","params":{"x":1}}`)
	})

	select {
	case message := <-notifications:
		if message.Method != "session/update" || !strings.Contains(string(message.Params), `"x":1`) {
			t.Fatalf("notification = %#v", message)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for notification")
	}
	_ = conn
}

func TestConnRequestHandlerResponds(t *testing.T) {
	conn := newPipeConn(t, ConnOptions{RequestHandlers: map[string]RequestHandler{
		"session/request_permission": func(ctx context.Context, method string, params json.RawMessage) (any, error) {
			return map[string]any{"outcome": map[string]string{"outcome": "selected", "optionId": "allow"}}, nil
		},
	}}, func(server net.Conn, reader *bufio.Reader) {
		defer server.Close()
		writeRawFrame(t, server, `{"jsonrpc":"2.0","id":99,"method":"session/request_permission","params":{"toolCall":{}}}`)
		response := readWireMessage(t, reader)
		if string(response.ID) != "99" {
			t.Errorf("response id = %s", response.ID)
		}
		if response.Error != nil {
			t.Errorf("response error = %#v", response.Error)
		}
		if !strings.Contains(string(response.Result), `"allow"`) {
			t.Errorf("response result = %s", response.Result)
		}
	})

	waitForConnDone(t, conn)
}

func TestConnUnknownRequestMethodRespondsMethodNotFound(t *testing.T) {
	conn := newPipeConn(t, ConnOptions{}, func(server net.Conn, reader *bufio.Reader) {
		defer server.Close()
		writeRawFrame(t, server, `{"jsonrpc":"2.0","id":7,"method":"unknown/method","params":{}}`)
		response := readWireMessage(t, reader)
		if response.Error == nil || response.Error.Code != -32601 {
			t.Errorf("response error = %#v", response.Error)
		}
	})

	waitForConnDone(t, conn)
}

func waitForConnDone(t *testing.T, conn *Conn) {
	t.Helper()
	select {
	case <-conn.Done():
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for connection shutdown")
	}
}

func TestInitializeUsesV1Shape(t *testing.T) {
	conn := newPipeConn(t, ConnOptions{}, func(server net.Conn, reader *bufio.Reader) {
		defer server.Close()
		message := readWireMessage(t, reader)
		var params map[string]json.RawMessage
		if err := json.Unmarshal(message.Params, &params); err != nil {
			t.Errorf("decode params: %v", err)
		}
		if _, ok := params["clientCapabilities"]; !ok {
			t.Errorf("v1 initialize missing clientCapabilities: %s", message.Params)
		}
		if _, ok := params["clientInfo"]; !ok {
			t.Errorf("v1 initialize missing clientInfo: %s", message.Params)
		}
		if _, ok := params["capabilities"]; ok {
			t.Errorf("v1 initialize unexpectedly used v2 capabilities: %s", message.Params)
		}
		writeRawFrame(t, server, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1,"agentCapabilities":{"x":true},"agentInfo":{"name":"devin"}}}`, message.ID))
	})

	result, err := conn.Initialize(context.Background(), 1)
	if err != nil {
		t.Fatalf("Initialize: %v", err)
	}
	if result.ProtocolVersion != 1 || !strings.Contains(string(result.AgentCapabilities), `"x":true`) {
		t.Fatalf("initialize result = %#v", result)
	}
}

func TestInitializeUsesV2Shape(t *testing.T) {
	conn := newPipeConn(t, ConnOptions{}, func(server net.Conn, reader *bufio.Reader) {
		defer server.Close()
		message := readWireMessage(t, reader)
		var params map[string]json.RawMessage
		if err := json.Unmarshal(message.Params, &params); err != nil {
			t.Errorf("decode params: %v", err)
		}
		if _, ok := params["capabilities"]; !ok {
			t.Errorf("v2 initialize missing capabilities: %s", message.Params)
		}
		if _, ok := params["info"]; !ok {
			t.Errorf("v2 initialize missing info: %s", message.Params)
		}
		if _, ok := params["clientCapabilities"]; ok {
			t.Errorf("v2 initialize unexpectedly used v1 clientCapabilities: %s", message.Params)
		}
		writeRawFrame(t, server, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":2,"capabilities":{"x":true},"info":{"name":"devin"}}}`, message.ID))
	})

	result, err := conn.Initialize(context.Background(), 2)
	if err != nil {
		t.Fatalf("Initialize: %v connErr=%v", err, conn.Err())
	}
	if result.ProtocolVersion != 2 || !strings.Contains(string(result.AgentCapabilities), `"x":true`) {
		t.Fatalf("initialize result = %#v", result)
	}
}

func TestConnPendingCallFailsWhenTransportCloses(t *testing.T) {
	clientNet, serverNet := net.Pipe()
	conn := NewConn(clientNet, clientNet, ConnOptions{})
	defer conn.Close()
	serverReader := bufio.NewReader(serverNet)
	go func() {
		_, _ = serverReader.ReadBytes('\n')
		_ = serverNet.Close()
	}()

	_, err := conn.Call(context.Background(), "test/close", nil)
	if !errors.Is(err, ErrClosed) {
		t.Fatalf("Call error = %v", err)
	}
}

func TestConnIgnoresMalformedNoiseAndReadsLargeFrames(t *testing.T) {
	largeText := strings.Repeat("x", 256*1024)
	conn := newPipeConn(t, ConnOptions{}, func(server net.Conn, reader *bufio.Reader) {
		defer server.Close()
		message := readWireMessage(t, reader)
		writeRawFrame(t, server, `this is not json`)
		result, _ := json.Marshal(map[string]string{"text": largeText})
		writeRawFrame(t, server, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s}`, message.ID, result))
	})

	result, err := conn.Call(context.Background(), "test/large", nil)
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if !strings.Contains(string(result), largeText[:100]) {
		t.Fatalf("large result length = %d", len(result))
	}
}

func TestConcurrentCallsCompleteIndependently(t *testing.T) {
	conn := newPipeConn(t, ConnOptions{}, func(server net.Conn, reader *bufio.Reader) {
		defer server.Close()
		first := readWireMessage(t, reader)
		second := readWireMessage(t, reader)
		writeRawFrame(t, server, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"order":"second"}}`, second.ID))
		writeRawFrame(t, server, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"order":"first"}}`, first.ID))
	})

	var wg sync.WaitGroup
	results := make([]string, 2)
	for i := range results {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			result, err := conn.Call(context.Background(), "test/concurrent", map[string]int{"index": index})
			if err != nil {
				results[index] = err.Error()
				return
			}
			results[index] = string(result)
		}(i)
	}
	wg.Wait()
	for _, result := range results {
		if !strings.Contains(result, `"order"`) {
			t.Fatalf("result = %q", result)
		}
	}
}

func TestConnNotificationHandlerDoesNotBlockReadLoop(t *testing.T) {
	handlerStarted := make(chan struct{})
	releaseHandler := make(chan struct{})
	conn := newPipeConn(t, ConnOptions{NotificationHandler: func(method string, params json.RawMessage) {
		close(handlerStarted)
		<-releaseHandler
	}}, func(server net.Conn, reader *bufio.Reader) {
		defer server.Close()
		writeRawFrame(t, server, `{"jsonrpc":"2.0","method":"session/update","params":{}}`)
		message := readWireMessage(t, reader)
		writeRawFrame(t, server, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"ok":true}}`, message.ID))
	})

	<-handlerStarted
	result, err := conn.Call(context.Background(), "test/after-notification", nil)
	close(releaseHandler)
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if !strings.Contains(string(result), `"ok":true`) {
		t.Fatalf("result = %s", result)
	}
}

func TestConnWriteTimeoutClosesTransport(t *testing.T) {
	clientNet, serverNet := net.Pipe()
	defer serverNet.Close()
	conn := NewConn(clientNet, clientNet, ConnOptions{WriteTimeout: 30 * time.Millisecond})

	started := time.Now()
	err := conn.Notify(context.Background(), "test/blocked-write", nil)
	if !errors.Is(err, ErrWriteTimeout) {
		t.Fatalf("Notify error = %v, want %v", err, ErrWriteTimeout)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("blocked write took %s", elapsed)
	}
	if conn.Err() == nil || !strings.Contains(conn.Err().Error(), ErrWriteTimeout.Error()) {
		t.Fatalf("connection error = %v", conn.Err())
	}

	started = time.Now()
	if err := conn.Notify(context.Background(), "test/after-fatal-write", nil); !errors.Is(err, ErrClosed) {
		t.Fatalf("post-fatal Notify error = %v, want %v", err, ErrClosed)
	}
	if elapsed := time.Since(started); elapsed > 100*time.Millisecond {
		t.Fatalf("post-fatal write blocked for %s", elapsed)
	}
	waitForConnDone(t, conn)
}

func TestConnWriteRespectsCallerCancellation(t *testing.T) {
	clientNet, serverNet := net.Pipe()
	defer serverNet.Close()
	conn := NewConn(clientNet, clientNet, ConnOptions{WriteTimeout: time.Hour})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	started := time.Now()
	err := conn.Notify(ctx, "test/cancelled-write", nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Notify error = %v, want %v", err, context.DeadlineExceeded)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("cancelled write took %s", elapsed)
	}
	if conn.Err() != nil {
		t.Fatalf("caller cancellation poisoned the transport: %v", conn.Err())
	}
	_ = serverNet.Close()
	waitForConnDone(t, conn)
}

func TestConnWriteCallerCancellationDoesNotCorruptNextFrame(t *testing.T) {
	clientNet, serverNet := net.Pipe()
	defer serverNet.Close()
	conn := NewConn(clientNet, clientNet, ConnOptions{WriteTimeout: time.Second})
	defer conn.Close()
	serverReader := bufio.NewReader(serverNet)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := conn.Notify(ctx, "test/cancelled-write", nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cancelled Notify error = %v, want %v", err, context.DeadlineExceeded)
	}

	line, err := serverReader.ReadBytes('\n')
	if err != nil {
		t.Fatalf("read cancelled frame after unblocking server: %v", err)
	}
	if !strings.Contains(string(line), "test/cancelled-write") {
		t.Fatalf("first frame = %q", line)
	}

	writeResult := make(chan error, 1)
	go func() {
		writeResult <- conn.Notify(context.Background(), "test/next-write", nil)
	}()
	line, err = serverReader.ReadBytes('\n')
	if err != nil {
		t.Fatalf("read next frame: %v", err)
	}
	if err := <-writeResult; err != nil {
		t.Fatalf("next Notify after caller cancellation: %v", err)
	}
	if !strings.Contains(string(line), "test/next-write") {
		t.Fatalf("next frame = %q", line)
	}
}

func TestConnMatchesStringEchoOfNumericRequestID(t *testing.T) {
	conn := newPipeConn(t, ConnOptions{}, func(server net.Conn, reader *bufio.Reader) {
		defer server.Close()
		message := readWireMessage(t, reader)
		writeRawFrame(t, server, `{"jsonrpc":"2.0","id":"`+string(message.ID)+`","result":{"ok":true}}`)
	})

	result, err := conn.Call(context.Background(), "test/string-id", nil)
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if !strings.Contains(string(result), `"ok":true`) {
		t.Fatalf("result = %s", result)
	}
}
