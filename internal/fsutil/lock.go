package fsutil

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// Lock waits for the exclusive right to rewrite a state file, across
// processes, and returns the function that gives it back. The lock is held on
// a file next to it, left in place: AtomicWrite replaces the state file
// itself, and a lock on the replaced one would exclude nobody. The system
// releases it if the process dies.
func Lock(filename string) (unlock func(), err error) {
	f, err := os.OpenFile(filename+".lock", os.O_CREATE|os.O_RDWR, StateFilePerm)
	if err != nil {
		return nil, fmt.Errorf("failed to open lock file: %w", err)
	}

	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	// A filesystem without locks still has to work, unprotected
	if err != nil && !errors.Is(err, errors.ErrUnsupported) && !errors.Is(err, syscall.ENOLCK) {
		_ = f.Close()
		return nil, fmt.Errorf("failed to lock %s: %w", filename, err)
	}
	return func() { _ = f.Close() }, nil
}
