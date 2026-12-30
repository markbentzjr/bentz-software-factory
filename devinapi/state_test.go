package devinapi

import "testing"

func TestMapState(t *testing.T) {
	tests := []struct {
		name   string
		status SessionStatus
		detail *SessionStatusDetail
		want   State
	}{
		{name: "new is queued", status: SessionStatusNew, want: StateQueued},
		{name: "claimed is queued", status: SessionStatusClaimed, want: StateQueued},
		{name: "resuming is queued", status: SessionStatusResuming, want: StateQueued},
		{name: "running without detail", status: SessionStatusRunning, want: StateRunning},
		{name: "running working", status: SessionStatusRunning, detail: ptr(SessionStatusDetailWorking), want: StateRunning},
		{name: "running waiting for user", status: SessionStatusRunning, detail: ptr(SessionStatusDetailWaitingForUser), want: StateWaitingForUser},
		{name: "running waiting for approval", status: SessionStatusRunning, detail: ptr(SessionStatusDetailWaitingForApproval), want: StateWaitingForApproval},
		{name: "running finished", status: SessionStatusRunning, detail: ptr(SessionStatusDetailFinished), want: StateCompleted},
		{name: "exit is completed", status: SessionStatusExit, want: StateCompleted},
		{name: "error is failed", status: SessionStatusError, want: StateFailed},
		{name: "suspended inactivity", status: SessionStatusSuspended, detail: ptr(SessionStatusDetailInactivity), want: StateSuspended},
		{name: "suspended quota", status: SessionStatusSuspended, detail: ptr(SessionStatusDetailOutOfCredits), want: StateSuspended},
		{name: "suspended finished", status: SessionStatusSuspended, detail: ptr(SessionStatusDetailFinished), want: StateCompleted},
		{name: "suspended user request", status: SessionStatusSuspended, detail: ptr(SessionStatusDetailUserRequest), want: StateCancelled},
		{name: "suspended error", status: SessionStatusSuspended, detail: ptr(SessionStatusDetailError), want: StateFailed},
		{name: "unknown", status: SessionStatus("unexpected"), want: StateUnknown},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := MapState(tt.status, tt.detail); got != tt.want {
				t.Errorf("MapState(%q, %v) = %q, want %q", tt.status, tt.detail, got, tt.want)
			}
		})
	}
}

func TestStateIsTerminal(t *testing.T) {
	for _, state := range []State{StateCompleted, StateFailed, StateCancelled} {
		if !state.IsTerminal() {
			t.Errorf("%s.IsTerminal() = false, want true", state)
		}
	}
	for _, state := range []State{StateUnknown, StateQueued, StateRunning, StateWaitingForUser, StateWaitingForApproval, StateSuspended} {
		if state.IsTerminal() {
			t.Errorf("%s.IsTerminal() = true, want false", state)
		}
	}
}
