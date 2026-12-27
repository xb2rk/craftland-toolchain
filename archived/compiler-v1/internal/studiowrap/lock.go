package studiowrap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"craftland/compiler/internal/filelock"
)

// projectLock serializes builds for one project root. It is an OS advisory
// lock on a handle held for the whole compile: the kernel releases it the
// moment the process dies, so a killed compiler can never leave stale lock
// state that later runs must wait out or reclaim by guessing from mtimes
// and pids. The lock file is persistent (never deleted) and its pid line is
// diagnostic only — it names the holder in timeout errors, never decides
// correctness.
type projectLock struct {
	path string
	lock *filelock.Lock
	once sync.Once
}

func lockNameForPath(path string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(path))))
	return hex.EncodeToString(sum[:8]) + ".lock"
}

func acquireProjectLock(ctx context.Context, path string, timeout, poll time.Duration) (*projectLock, error) {
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	if poll <= 0 {
		poll = 25 * time.Millisecond
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(timeout)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		lk, err := filelock.Acquire(path)
		if err == nil {
			writeLockDiagnostic(lk)
			return &projectLock{path: path, lock: lk}, nil
		}
		if !errors.Is(err, filelock.ErrBusy) {
			return nil, err
		}
		if !time.Now().Before(deadline) {
			return nil, lockBusyError(path, timeout)
		}
		wait := poll
		if remaining := time.Until(deadline); remaining < wait {
			wait = remaining
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

func lockBusyError(path string, timeout time.Duration) error {
	base := filepath.Base(path)
	if pid, ok := readLockPID(path); ok && pid > 0 {
		return fmt.Errorf("project lock busy: %s (held by pid %d, waited %s)", base, pid, timeout)
	}
	return fmt.Errorf("project lock busy: %s (waited %s)", base, timeout)
}

// writeLockDiagnostic records the holder pid for timeout messages. It is
// best-effort and purely informational. The text starts at offset 1: on
// Windows the locked first byte cannot be read through another handle, so
// both the write (through the lock handle itself) and the read skip it.
func writeLockDiagnostic(lk *filelock.Lock) {
	diag := fmt.Sprintf("pid=%d\nstarted=%s\n", os.Getpid(), time.Now().UTC().Format(time.RFC3339Nano))
	_, _ = lk.File().WriteAt([]byte(diag), 1)
}

func readLockPID(path string) (int, bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	if _, err := f.Seek(1, 0); err != nil {
		return 0, false
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return 0, false
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "pid=") {
			pid, err := strconv.Atoi(strings.TrimPrefix(line, "pid="))
			return pid, err == nil
		}
	}
	return 0, false
}

func (l *projectLock) Release() {
	if l == nil {
		return
	}
	l.once.Do(func() {
		if l.lock != nil {
			_ = l.lock.Release()
		}
	})
}

var errEmptyOutput = errors.New("empty output directory")
