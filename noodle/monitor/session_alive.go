package monitor

// SessionIsRemote reports whether the session is backed by a remote runtime
// rather than a local child process.
func SessionIsRemote(runtimeDir, sessionID string) bool {
	runtime, err := readSessionRuntime(runtimeDir, sessionID)
	return err == nil && isRemoteRuntimeName(runtime)
}

func isRemoteRuntimeName(runtime string) bool {
	return runtime != "" && runtime != "process" && runtime != "tmux"
}

// SessionAlive reports liveness using the transport appropriate for the
// session runtime. Local sessions use their child PID. Remote sessions use the
// heartbeat maintained by their polling representative.
func SessionAlive(runtimeDir, sessionID string) bool {
	runtime, err := readSessionRuntime(runtimeDir, sessionID)
	if err == nil && isRemoteRuntimeName(runtime) {
		observer := NewHeartbeatObserver(runtimeDir)
		observation, err := observer.Observe(sessionID)
		return err == nil && observation.Alive
	}
	return SessionPIDAlive(runtimeDir, sessionID)
}
