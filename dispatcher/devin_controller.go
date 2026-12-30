package dispatcher

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/markbentzjr/noodle/acp"
)

type queuedDevinPrompt struct {
	text      string
	delivered chan error
}

type devinController struct {
	conn            *acp.Conn
	sessionID       string
	protocolVersion int
	terminal        func(reason string)

	mu           sync.Mutex
	state        turnState
	turnDone     chan struct{}
	queue        []queuedDevinPrompt
	turnSequence uint64
	closing      bool
}

func newDevinController(conn *acp.Conn, sessionID string, protocolVersion int) *devinController {
	return newDevinControllerWithTerminal(conn, sessionID, protocolVersion, nil)
}

func newDevinControllerWithTerminal(conn *acp.Conn, sessionID string, protocolVersion int, terminal func(reason string)) *devinController {
	return &devinController{
		conn:            conn,
		sessionID:       sessionID,
		protocolVersion: protocolVersion,
		terminal:        terminal,
		state:           turnIdle,
		turnDone:        make(chan struct{}),
	}
}

func (c *devinController) Steerable() bool { return true }

func (c *devinController) SendMessage(ctx context.Context, prompt string) error {
	queued := queuedDevinPrompt{text: prompt, delivered: make(chan error, 1)}

	c.mu.Lock()
	if c.closing {
		c.mu.Unlock()
		return acp.ErrClosed
	}
	if c.state == turnIdle || c.state == turnInterrupted {
		c.state = turnActive
		c.turnDone = make(chan struct{})
		c.turnSequence++
		sequence := c.turnSequence
		c.mu.Unlock()
		err := c.deliverPrompt(queued, sequence)
		if err != nil {
			c.signalTerminal("write devin prompt: " + err.Error())
			c.finishTurn(sequence, false)
		}
		return err
	}
	c.queue = append(c.queue, queued)
	c.mu.Unlock()

	select {
	case err := <-queued.delivered:
		return err
	case <-ctx.Done():
		if c.removeQueuedPrompt(queued) {
			return ctx.Err()
		}
		return <-queued.delivered
	case <-c.conn.Done():
		if c.removeQueuedPrompt(queued) {
			return acp.ErrClosed
		}
		return <-queued.delivered
	}
}

func (c *devinController) Interrupt(ctx context.Context) error {
	c.mu.Lock()
	if c.state == turnIdle || c.state == turnInterrupted {
		c.mu.Unlock()
		return nil
	}

	done := c.turnDone
	shouldCancel := c.state == turnActive
	if shouldCancel {
		c.state = turnInterrupting
	}
	c.mu.Unlock()

	if shouldCancel {
		if err := c.conn.Notify(ctx, "session/cancel", map[string]string{"sessionId": c.sessionID}); err != nil {
			c.mu.Lock()
			if c.state == turnInterrupting {
				c.state = turnActive
			}
			c.mu.Unlock()
			return fmt.Errorf("write devin cancel: %w", err)
		}
	}

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-c.conn.Done():
		return acp.ErrClosed
	case <-time.After(claudeInterruptTimeout):
		return fmt.Errorf("interrupt timed out after %s", claudeInterruptTimeout)
	}
}

func (c *devinController) NotifyEvent(eventType string, sequence uint64) bool {
	switch eventType {
	case "result", "complete":
		return c.finishTurn(sequence, false)
	case "cancelled":
		return c.finishTurn(sequence, true)
	case "terminal_error":
		return c.failTurn()
	default:
		return false
	}
}

func (c *devinController) startInitialPrompt(prompt string) error {
	queued := queuedDevinPrompt{text: prompt, delivered: make(chan error, 1)}
	c.mu.Lock()
	if c.state != turnIdle {
		c.mu.Unlock()
		return fmt.Errorf("devin session already has an active turn")
	}
	c.state = turnActive
	c.turnDone = make(chan struct{})
	c.turnSequence++
	sequence := c.turnSequence
	c.mu.Unlock()
	err := c.deliverPrompt(queued, sequence)
	if err != nil {
		c.finishTurn(sequence, false)
	}
	return err
}

func (c *devinController) deliverPrompt(queued queuedDevinPrompt, sequence uint64) error {
	params := map[string]any{
		"sessionId": c.sessionID,
		"prompt": []map[string]string{{
			"type": "text",
			"text": queued.text,
		}},
	}
	call, err := c.conn.StartCall(context.Background(), "session/prompt", params)
	queued.delivered <- err
	if err != nil {
		return fmt.Errorf("write devin prompt: %w", err)
	}
	go c.observePromptCall(call, sequence)
	return nil
}

func (c *devinController) observePromptCall(call *acp.PendingCall, sequence uint64) {
	result, err := call.Await(context.Background())
	if err != nil {
		c.signalTerminal("prompt rpc error: " + err.Error())
		c.finishTurn(sequence, false)
		return
	}
	_ = result
}

func (c *devinController) signalTerminal(reason string) {
	if c.terminal != nil {
		c.terminal(reason)
	}
}

func (c *devinController) failTurn() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closing {
		return true
	}
	if c.state == turnActive || c.state == turnInterrupting {
		close(c.turnDone)
	}
	for _, queued := range c.queue {
		queued.delivered <- fmt.Errorf("devin turn failed")
	}
	c.queue = nil
	c.state = turnIdle
	c.closing = true
	return true
}

func (c *devinController) finishTurn(sequence uint64, cancelled bool) bool {
	c.mu.Lock()
	if sequence != 0 && sequence != c.turnSequence {
		c.mu.Unlock()
		return false
	}
	if c.state != turnActive && c.state != turnInterrupting {
		closing := c.closing
		c.mu.Unlock()
		return closing
	}

	interrupted := cancelled || c.state == turnInterrupting
	close(c.turnDone)
	if len(c.queue) == 0 {
		if interrupted {
			c.state = turnInterrupted
			c.mu.Unlock()
			return false
		}
		c.state = turnIdle
		c.closing = true
		c.mu.Unlock()
		return true
	}

	queued := c.queue[0]
	c.queue = c.queue[1:]
	c.state = turnActive
	c.turnDone = make(chan struct{})
	c.turnSequence++
	nextSequence := c.turnSequence
	c.mu.Unlock()

	go func() {
		if err := c.deliverPrompt(queued, nextSequence); err != nil {
			c.signalTerminal("write devin prompt: " + err.Error())
			c.finishTurn(nextSequence, false)
		}
	}()
	return false
}

func (c *devinController) removeQueuedPrompt(target queuedDevinPrompt) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, queued := range c.queue {
		if queued.text == target.text && queued.delivered == target.delivered {
			c.queue = append(c.queue[:i], c.queue[i+1:]...)
			return true
		}
	}
	return false
}

var _ AgentController = (*devinController)(nil)
