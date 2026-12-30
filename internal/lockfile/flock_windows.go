//go:build windows

package lockfile

import (
	"math"

	"golang.org/x/sys/windows"
)

// lockOffset is the single byte every acquirer locks. Windows byte-range
// locks deny reads through other handles, so locking file content would make
// the diagnostic PID unreadable. Lock one byte far beyond the end of any
// lock file instead; LockFileEx permits ranges beyond EOF without extending
// the file.
const lockOffset uint64 = math.MaxInt64 - 1

// tryFlock attempts a non-blocking exclusive lock. Returns true if acquired.
func tryFlock(fd uintptr) (bool, error) {
	overlapped := windows.Overlapped{
		Offset:     uint32(lockOffset & math.MaxUint32),
		OffsetHigh: uint32(lockOffset >> 32),
	}
	err := windows.LockFileEx(
		windows.Handle(fd),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0,
		1,
		0,
		&overlapped,
	)
	if err == nil {
		return true, nil
	}
	// ERROR_LOCK_VIOLATION means another process holds the lock.
	if err == windows.ERROR_LOCK_VIOLATION {
		return false, nil
	}
	return false, err
}
