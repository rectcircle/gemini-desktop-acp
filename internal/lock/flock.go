package lock

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// FileLock provides a cross-process advisory exclusive lock using flock(2).
// Following GeminiDock's instant-dispatch-lock pattern, callers only hold the
// lock during the brief UI dispatch window and release it immediately after
// Gemini.app accepts the prompt, enabling concurrent server-side execution.
type FileLock struct {
	path string
	file *os.File
}

// Acquire acquires an exclusive non-blocking flock in a polling loop until
// acquired or ctx is canceled/expired.
func Acquire(ctx context.Context, path string) (*FileLock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create lock dir: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open lock file %s: %w", path, err)
	}

	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()

	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			// Record holder PID for observability/debugging.
			_ = f.Truncate(0)
			_, _ = f.Seek(0, 0)
			_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
			return &FileLock{path: path, file: f}, nil
		}
		if err != syscall.EWOULDBLOCK && err != syscall.EAGAIN {
			_ = f.Close()
			return nil, fmt.Errorf("flock %s: %w", path, err)
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, fmt.Errorf("wait for lock %s: %w", path, ctx.Err())
		case <-ticker.C:
		}
	}
}

// Release unlocks and closes the underlying file descriptor.
func (l *FileLock) Release() error {
	if l == nil || l.file == nil {
		return nil
	}
	f := l.file
	l.file = nil
	unlockErr := syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	closeErr := f.Close()
	if unlockErr != nil {
		return unlockErr
	}
	return closeErr
}

// TryAcquire attempts a single non-blocking exclusive flock on path.
// Returns (lock, true, nil) on success, or (nil, false, nil) if already held.
func TryAcquire(path string) (*FileLock, bool, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, false, fmt.Errorf("create lock dir: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, fmt.Errorf("open lock file %s: %w", path, err)
	}
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err == nil {
		_ = f.Truncate(0)
		_, _ = f.Seek(0, 0)
		_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
		return &FileLock{path: path, file: f}, true, nil
	}
	_ = f.Close()
	if err == syscall.EWOULDBLOCK || err == syscall.EAGAIN {
		return nil, false, nil
	}
	return nil, false, fmt.Errorf("flock %s: %w", path, err)
}

// AcquireSlot acquires one of maxSlots cross-process concurrency slot locks
// (slot-0.lock .. slot-(maxSlots-1).lock) in dir, polling until one is free or ctx ends.
func AcquireSlot(ctx context.Context, dir string, maxSlots int) (*FileLock, error) {
	if maxSlots <= 0 {
		return nil, nil
	}
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()

	for {
		for i := 0; i < maxSlots; i++ {
			p := filepath.Join(dir, fmt.Sprintf("slot-%d.lock", i))
			fl, ok, err := TryAcquire(p)
			if err != nil {
				return nil, err
			}
			if ok {
				return fl, nil
			}
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("wait for concurrency slot (max=%d): %w", maxSlots, ctx.Err())
		case <-ticker.C:
		}
	}
}
