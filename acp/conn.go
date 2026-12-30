package acp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var ErrClosed = errors.New("acp connection closed")
var ErrWriteTimeout = errors.New("acp write timed out")

const defaultWriteTimeout = 5 * time.Second

type Error struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

type RequestHandler func(ctx context.Context, method string, params json.RawMessage) (any, error)

type NotificationHandler func(method string, params json.RawMessage)

type ConnOptions struct {
	RequestHandlers     map[string]RequestHandler
	NotificationHandler NotificationHandler
	WriteTimeout        time.Duration
}

type Conn struct {
	reader *bufio.Reader
	writer *bufio.Writer
	closer []io.Closer

	writeMu      sync.Mutex
	writeTimeout time.Duration
	nextID       atomic.Int64

	pendingMu sync.Mutex
	pending   map[string]*PendingCall

	handlersMu sync.RWMutex
	handlers   map[string]RequestHandler

	notificationHandler atomic.Value

	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}

	closing atomic.Bool

	errMu sync.RWMutex
	err   error
}

type wireMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	Result  json.RawMessage `json:"result"`
	Error   *Error          `json:"error"`
}

type rpcResponse struct {
	Result json.RawMessage
	Error  *Error
}

type PendingCall struct {
	conn *Conn
	key  string
	done chan struct{}

	once      sync.Once
	result    json.RawMessage
	err       error
	responded bool
}

func NewConn(r io.Reader, w io.Writer, opts ConnOptions) *Conn {
	ctx, cancel := context.WithCancel(context.Background())
	writeTimeout := opts.WriteTimeout
	if writeTimeout <= 0 {
		writeTimeout = defaultWriteTimeout
	}
	conn := &Conn{
		reader:       bufio.NewReaderSize(r, 64*1024),
		writer:       bufio.NewWriter(w),
		writeTimeout: writeTimeout,
		pending:      map[string]*PendingCall{},
		handlers:     map[string]RequestHandler{},
		ctx:          ctx,
		cancel:       cancel,
		done:         make(chan struct{}),
	}
	if rc, ok := r.(io.Closer); ok {
		conn.closer = append(conn.closer, rc)
	}
	if wc, ok := w.(io.Closer); ok {
		conn.closer = append(conn.closer, wc)
	}
	for method, handler := range opts.RequestHandlers {
		conn.handlers[method] = handler
	}
	if opts.NotificationHandler != nil {
		conn.notificationHandler.Store(opts.NotificationHandler)
	}
	go conn.readLoop()
	return conn
}

func (c *Conn) Close() error {
	if c.closing.CompareAndSwap(false, true) {
		c.cancel()
		c.failAllPending(ErrClosed)
		for _, closer := range c.closer {
			closer := closer
			go func() {
				_ = closer.Close()
			}()
		}
	}
	return nil
}

func (c *Conn) Wait() {
	<-c.done
}

func (c *Conn) Done() <-chan struct{} {
	return c.done
}

func (c *Conn) Err() error {
	c.errMu.RLock()
	defer c.errMu.RUnlock()
	return c.err
}

func (c *Conn) RegisterHandler(method string, handler RequestHandler) {
	c.handlersMu.Lock()
	defer c.handlersMu.Unlock()
	if handler == nil {
		delete(c.handlers, method)
		return
	}
	c.handlers[method] = handler
}

func (c *Conn) SetNotificationHandler(handler NotificationHandler) {
	if handler == nil {
		c.notificationHandler.Store(NotificationHandler(nil))
		return
	}
	c.notificationHandler.Store(handler)
}

func (c *Conn) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	call, err := c.StartCall(ctx, method, params)
	if err != nil {
		return nil, err
	}
	return call.AwaitContext(ctx)
}

func (c *Conn) StartCall(ctx context.Context, method string, params any) (*PendingCall, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c.closing.Load() {
		return nil, ErrClosed
	}
	id := c.nextID.Add(1)
	key := normalizeRequestID(json.RawMessage(strconv.FormatInt(id, 10)))
	call := &PendingCall{conn: c, key: key, done: make(chan struct{})}
	c.pendingMu.Lock()
	c.pending[key] = call
	c.pendingMu.Unlock()

	message := struct {
		JSONRPC string `json:"jsonrpc"`
		ID      int64  `json:"id"`
		Method  string `json:"method"`
		Params  any    `json:"params,omitempty"`
	}{JSONRPC: "2.0", ID: id, Method: method, Params: params}
	if err := c.writeJSON(ctx, message); err != nil {
		c.removePending(key, call)
		select {
		case <-call.done:
			if call.responded {
				return call, nil
			}
		default:
		}
		call.complete(err)
		return nil, err
	}
	return call, nil
}

func (c *Conn) Notify(ctx context.Context, method string, params any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.closing.Load() {
		return ErrClosed
	}
	message := struct {
		JSONRPC string `json:"jsonrpc"`
		Method  string `json:"method"`
		Params  any    `json:"params,omitempty"`
	}{JSONRPC: "2.0", Method: method, Params: params}
	return c.writeJSON(ctx, message)
}

func (p *PendingCall) Await(ctx context.Context) (json.RawMessage, error) {
	return p.AwaitContext(ctx)
}

func (p *PendingCall) AwaitContext(ctx context.Context) (json.RawMessage, error) {
	select {
	case <-p.done:
		return p.result, p.err
	case <-ctx.Done():
		if p.conn.removePending(p.key, p) {
			p.complete(ctx.Err())
		}
		<-p.done
		return p.result, p.err
	case <-p.conn.done:
		if p.conn.removePending(p.key, p) {
			p.complete(ErrClosed)
		}
		<-p.done
		return p.result, p.err
	}
}

func (p *PendingCall) complete(err error) {
	p.once.Do(func() {
		p.err = err
		close(p.done)
	})
}

func (p *PendingCall) completeResult(result json.RawMessage, rpcErr *Error) {
	p.once.Do(func() {
		p.result = result
		p.responded = true
		if rpcErr != nil {
			p.err = rpcErr
		}
		close(p.done)
	})
}

func (c *Conn) removePending(key string, call *PendingCall) bool {
	c.pendingMu.Lock()
	defer c.pendingMu.Unlock()
	current, ok := c.pending[key]
	if !ok || current != call {
		return false
	}
	delete(c.pending, key)
	return true
}

func (c *Conn) failAllPending(err error) {
	c.pendingMu.Lock()
	pending := make([]*PendingCall, 0, len(c.pending))
	for key, call := range c.pending {
		pending = append(pending, call)
		delete(c.pending, key)
	}
	c.pendingMu.Unlock()
	for _, call := range pending {
		call.complete(err)
	}
}

func (c *Conn) writeJSON(ctx context.Context, message any) error {
	payload, err := json.Marshal(message)
	if err != nil {
		return err
	}
	if err := c.lockWrites(ctx); err != nil {
		if errors.Is(err, ErrWriteTimeout) {
			c.transportFatal(err)
		}
		return err
	}
	if c.closing.Load() {
		c.writeMu.Unlock()
		return ErrClosed
	}

	frame := append(payload, '\n')
	result := make(chan error, 1)
	go func() {
		if _, err := c.writer.Write(frame); err != nil {
			result <- err
			return
		}
		result <- c.writer.Flush()
	}()

	timer := time.NewTimer(c.writeTimeout)
	select {
	case err := <-result:
		timer.Stop()
		if err != nil {
			c.transportFatal(err)
			c.writeMu.Unlock()
			return err
		}
		c.writeMu.Unlock()
		return nil
	case <-ctx.Done():
		timer.Stop()
		go func() {
			if err := <-result; err != nil {
				c.transportFatal(err)
			}
			c.writeMu.Unlock()
		}()
		return ctx.Err()
	case <-timer.C:
		c.transportFatal(ErrWriteTimeout)
		c.writeMu.Unlock()
		return ErrWriteTimeout
	case <-c.ctx.Done():
		timer.Stop()
		c.writeMu.Unlock()
		return ErrClosed
	}
}

func (c *Conn) lockWrites(ctx context.Context) error {
	waitStarted := time.Now()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if c.closing.Load() {
			return ErrClosed
		}
		if c.writeMu.TryLock() {
			return nil
		}
		if time.Since(waitStarted) >= c.writeTimeout {
			return ErrWriteTimeout
		}
		timer := time.NewTimer(time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-c.ctx.Done():
			timer.Stop()
			return ErrClosed
		case <-timer.C:
		}
	}
}

func (c *Conn) transportFatal(err error) {
	if err == nil {
		return
	}
	c.setErr(fmt.Errorf("write acp stream: %w", err))
	_ = c.Close()
}

func (c *Conn) readLoop() {
	var readErr error
	for {
		line, err := c.reader.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) != 0 {
			c.handleLine(bytes.TrimSpace(line))
		}
		if err != nil {
			if !errors.Is(err, io.EOF) && !c.closing.Load() {
				readErr = fmt.Errorf("read acp stream: %w", err)
			} else if errors.Is(err, io.EOF) && !c.closing.Load() {
				readErr = ErrClosed
			}
			break
		}
	}
	if readErr != nil && readErr != ErrClosed {
		c.setErr(readErr)
	}
	c.cancel()
	if readErr != nil {
		c.failAllPending(readErr)
	} else {
		c.failAllPending(ErrClosed)
	}
	close(c.done)
}

func (c *Conn) setErr(err error) {
	c.errMu.Lock()
	defer c.errMu.Unlock()
	if c.err == nil {
		c.err = err
	}
}

func (c *Conn) handleLine(line []byte) {
	var message wireMessage
	if err := json.Unmarshal(line, &message); err != nil {
		return
	}
	if message.Method != "" {
		if isRequestID(message.ID) {
			c.handleRequest(message)
		} else {
			c.handleNotification(message)
		}
		return
	}
	if isRequestID(message.ID) {
		c.handleResponse(message)
	}
}

func normalizeRequestID(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return ""
	}
	var number json.Number
	if err := json.Unmarshal(raw, &number); err == nil {
		if integer, err := number.Int64(); err == nil {
			return "n:" + strconv.FormatInt(integer, 10)
		}
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		if integer, err := strconv.ParseInt(text, 10, 64); err == nil {
			return "n:" + strconv.FormatInt(integer, 10)
		}
		return "s:" + text
	}
	return "raw:" + trimmed
}

func isRequestID(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) != 0 && !bytes.Equal(trimmed, []byte("null"))
}

func (c *Conn) handleResponse(message wireMessage) {
	key := normalizeRequestID(message.ID)
	c.pendingMu.Lock()
	call, ok := c.pending[key]
	if ok {
		delete(c.pending, key)
	}
	c.pendingMu.Unlock()
	if !ok {
		return
	}
	call.completeResult(message.Result, message.Error)
}

func (c *Conn) handleNotification(message wireMessage) {
	handlerValue := c.notificationHandler.Load()
	if handlerValue == nil {
		return
	}
	handler, ok := handlerValue.(NotificationHandler)
	if !ok || handler == nil {
		return
	}
	go handler(message.Method, message.Params)
}

func (c *Conn) handleRequest(message wireMessage) {
	method := message.Method
	params := message.Params
	id := append(json.RawMessage(nil), bytes.TrimSpace(message.ID)...)
	go func() {
		c.handlersMu.RLock()
		handler := c.handlers[method]
		c.handlersMu.RUnlock()
		if handler == nil {
			_ = c.writeResponse(id, nil, &Error{Code: -32601, Message: "method not found"})
			return
		}
		result, err := handler(c.ctx, method, params)
		if err != nil {
			rpcErr, ok := err.(*Error)
			if !ok {
				rpcErr = &Error{Code: -32603, Message: err.Error()}
			}
			_ = c.writeResponse(id, nil, rpcErr)
			return
		}
		_ = c.writeResponse(id, result, nil)
	}()
}

func (c *Conn) writeResponse(id json.RawMessage, result any, rpcErr *Error) error {
	if rpcErr != nil {
		return c.writeJSON(c.ctx, struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id"`
			Error   *Error          `json:"error"`
		}{JSONRPC: "2.0", ID: id, Error: rpcErr})
	}
	return c.writeJSON(c.ctx, struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Result  any             `json:"result"`
	}{JSONRPC: "2.0", ID: id, Result: result})
}
