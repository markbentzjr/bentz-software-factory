package devinapi

// State is a small backend-neutral lifecycle state for polling runtimes. The
// raw Devin status and status detail remain available on Session; State only
// normalizes the combinations a poller usually branches on.
type State string

const (
	StateUnknown            State = "unknown"
	StateQueued             State = "queued"
	StateRunning            State = "running"
	StateWaitingForUser     State = "waiting_for_user"
	StateWaitingForApproval State = "waiting_for_approval"
	StateSuspended          State = "suspended"
	StateCompleted          State = "completed"
	StateFailed             State = "failed"
	StateCancelled          State = "cancelled"
)

// IsTerminal reports whether the state is a final outcome for the requested
// work. Suspended is not terminal because the session can be resumed.
func (s State) IsTerminal() bool {
	switch s {
	case StateCompleted, StateFailed, StateCancelled:
		return true
	default:
		return false
	}
}

// State maps the session's Devin status pair to a backend-neutral state.
func (s Session) State() State {
	return MapState(s.Status, s.StatusDetail)
}

// MapState maps a Devin status pair to a backend-neutral state. Suspension
// details that describe completion, termination, or an error are terminal;
// resumable suspension causes remain suspended.
func MapState(status SessionStatus, detail *SessionStatusDetail) State {
	switch status {
	case SessionStatusNew, SessionStatusClaimed, SessionStatusResuming:
		return StateQueued
	case SessionStatusRunning:
		if detail == nil {
			return StateRunning
		}
		switch *detail {
		case SessionStatusDetailFinished:
			return StateCompleted
		case SessionStatusDetailWaitingForUser:
			return StateWaitingForUser
		case SessionStatusDetailWaitingForApproval:
			return StateWaitingForApproval
		case SessionStatusDetailError:
			return StateFailed
		default:
			return StateRunning
		}
	case SessionStatusExit:
		return StateCompleted
	case SessionStatusError:
		return StateFailed
	case SessionStatusSuspended:
		if detail == nil {
			return StateSuspended
		}
		switch *detail {
		case SessionStatusDetailFinished:
			return StateCompleted
		case SessionStatusDetailUserRequest:
			return StateCancelled
		case SessionStatusDetailError:
			return StateFailed
		default:
			return StateSuspended
		}
	default:
		return StateUnknown
	}
}
