package subagentgate

import (
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/poteto/noodle/internal/lockfile"
)

const (
	hookLockWait    = 25 * time.Millisecond
	hookLockTimeout = 10 * time.Second
)

// hookLockPath returns a shared lock path for mutations to one project's
// hooks file. The lock lives outside the repository so it is not user-facing
// dirt. Locking is kernel-backed: crashes release the lock automatically and
// there is no stale lock file to reclaim.
func hookLockPath(projectPath string) string {
	hash := fnv.New128a()
	absolute, err := filepath.Abs(projectPath)
	if err != nil {
		absolute = projectPath
	}
	_, _ = hash.Write([]byte(strings.ToLower(absolute)))
	return filepath.Join(os.TempDir(), fmt.Sprintf("noodle-subagent-hook-%x.lock", hash.Sum(nil)))
}

func withHookLock(projectPath string, operation func() error) error {
	lockPath := hookLockPath(projectPath)
	deadline := time.Now().Add(hookLockTimeout)
	for {
		lock, err := lockfile.TryLock(lockPath)
		if err == nil {
			defer lock.Close()
			return operation()
		}
		var alreadyLocked *lockfile.AlreadyLockedError
		if !errors.As(err, &alreadyLocked) {
			return fmt.Errorf("acquire hooks file lock: %w", err)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("acquire hooks file lock: timed out")
		}
		time.Sleep(hookLockWait)
	}
}
