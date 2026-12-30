package dispatcher

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/poteto/noodle/acp"
)

type devinController struct {
	conn            *acp.Conn
	sessionID       string
	protocolVersion int

	mu            sync.Mutex
	state         turnState
	turnDone      chan struct{}
	pendingPrompt string
}

func newDevinController(conn *acp.Conn, sessionID string, protocolVersion int) *devinController {
	return &devinController{
		conn:            conn,
		sessionID:       sessionID,
		protocolVersion: protocolVersion,
		state:           turnIdle,
		turnDone:        make(chan struct{}),
	}
}

func (c *devinController) Steerable() bool { return true }

func (c *devinController) SendMessage(ctx context.Context, prompt string) error {
	c.mu.Lock()

	switch c.state {
	case turnIdle:
		err := c.startPromptLocked(prompt)
		c.mu.Unlock()
		return err

	case turnActive, turnInterrupting:
		c.pendingPrompt = prompt
		done := c.turnDone
		c.mu.Unlock()

		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}

		c.mu.Lock()
		if c.pendingPrompt != prompt {
			c.mu.Unlock()
			return nil
		}
		c.pendingPrompt = ""
		err := c.startPromptLocked(prompt)
		c.mu.Unlock()
		return err

	default:
		c.mu.Unlock()
		return fmt.Errorf("unknown turn state")
	}
}

func (c *devinController) Interrupt(ctx context.Context) error {
	c.mu.Lock()

	if c.state == turnIdle {
		c.mu.Unlock()
		return nil
	}

	done := c.turnDone
	if c.state == turnActive {
		c.state = turnInterrupting
		if err := c.conn.Notify(ctx, "session/cancel", map[string]string{"sessionId": c.sessionID}); err != nil {
			c.state = turnActive
			c.mu.Unlock()
			return fmt.Errorf("write devin cancel: %w", err)
		}
	}
	c.mu.Unlock()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(claudeInterruptTimeout):
		return fmt.Errorf("interrupt timed out after %s", claudeInterruptTimeout)
	}
}

func (c *devinController) NotifyEvent(eventType string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	switch eventType {
	case "result", "complete":
		if c.state == turnActive || c.state == turnInterrupting {
			c.state = turnIdle
			close(c.turnDone)
			c.drainPendingLocked()
		}
	}
}

func (c *devinController) startInitialPrompt(prompt string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.startPromptLocked(prompt)
}

func (c *devinController) startPromptLocked(prompt string) error {
	params := map[string]any{
		"sessionId": c.sessionID,
		"prompt": []map[string]string{{
			"type": "text",
			"text": prompt,
		}},
	}
	call, err := c.conn.StartCall(context.Background(), "session/prompt", params)
	if err != nil {
		return fmt.Errorf("write devin prompt: %w", err)
	}
	c.state = turnActive
	c.turnDone = make(chan struct{})
	go c.observePromptCall(call)
	return nil
}

func (c *devinController) observePromptCall(call *acp.PendingCall) {
	_, err := call.Await(context.Background())
	if err == nil && c.protocolVersion != 1 {
		return
	}
	c.mu.Lock()
	if c.state == turnActive || c.state == turnInterrupting {
		c.state = turnIdle
		close(c.turnDone)
		c.drainPendingLocked()
	}
	c.mu.Unlock()
}

func (c *devinController) drainPendingLocked() {
	if c.pendingPrompt == "" {
		return
	}
	prompt := c.pendingPrompt
	c.pendingPrompt = ""
	_ = c.startPromptLocked(prompt)
}

var _ AgentController = (*devinController)(nil)
