package studiowrap

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// projectLock is a heartbeat-refreshed file lock. The holder touches the file
// mtime periodically so a live long compile is never mistaken for an orphan;
// stale locks are reclaimed only after staleAfter without a heartbeat.
type projectLock struct {
	path  string
	token string
	stop  chan struct{}
	done  chan struct{}
	once  sync.Once
}

func lockNameForPath(path string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(path))))
	return hex.EncodeToString(sum[:8]) + ".lock"
}

func acquireProjectLock(ctx context.Context, path string, timeout, staleAfter, poll time.Duration) (*projectLock, error) {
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
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			token := newLockToken()
			_, writeErr := fmt.Fprintf(f, "token=%s\npid=%d\nstarted=%s\n",
				token, os.Getpid(), time.Now().UTC().Format(time.RFC3339Nano))
			closeErr := f.Close()
			if writeErr != nil || closeErr != nil {
				_ = os.Remove(path)
				if writeErr != nil {
					return nil, writeErr
				}
				return nil, closeErr
			}
			return startHeartbeat(path, token, staleAfter), nil
		}
		if !os.IsExist(err) && !existsFile(path) {
			return nil, err
		}
		if staleAfter > 0 {
			if info, statErr := os.Stat(path); statErr == nil && !info.IsDir() {
				stale := time.Since(info.ModTime()) > staleAfter
				if !stale {
					// Reclaim quickly when the owner PID is gone (common after killed/crashed compiler).
					if pid, ok := readLockPID(path); ok && pid > 0 && pid != os.Getpid() && !pidAlive(pid) && time.Since(info.ModTime()) > 5*time.Second {
						stale = true
					}
				}
				if stale {
					_ = os.Remove(path)
					continue
				}
			}
		}
		if !time.Now().Before(deadline) {
			return nil, fmt.Errorf("project lock busy: %s", filepath.Base(path))
		}
		remaining := time.Until(deadline)
		wait := poll
		if remaining < wait {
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

func startHeartbeat(path, token string, staleAfter time.Duration) *projectLock {
	interval := 10 * time.Second
	if staleAfter > 0 {
		if candidate := staleAfter / 3; candidate < interval {
			interval = candidate
		}
	}
	if interval < 10*time.Millisecond {
		interval = 10 * time.Millisecond
	}
	lk := &projectLock{
		path:  path,
		token: token,
		stop:  make(chan struct{}),
		done:  make(chan struct{}),
	}
	go func() {
		defer close(lk.done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-lk.stop:
				return
			case now := <-ticker.C:
				_ = os.Chtimes(path, now, now)
			}
		}
	}()
	return lk
}

func newLockToken() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err == nil {
		return hex.EncodeToString(b[:])
	}
	return fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano())
}

func existsFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func readLockPID(path string) (int, bool) {
	b, err := os.ReadFile(path)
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

func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	if runtime.GOOS == "windows" {
		out, err := exec.Command("tasklist", "/NH", "/FI", fmt.Sprintf("PID eq %d", pid)).Output()
		if err != nil {
			// If we can't tell, assume alive to avoid stealing a live lock.
			return true
		}
		return strings.Contains(string(out), strconv.Itoa(pid))
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	// On unix FindProcess succeeds even for dead pids; signal 0 is the real check.
	err = proc.Signal(os.Signal(nil))
	if err == nil {
		return true
	}
	// If signaling nil is not supported, fall back to assuming alive.
	return true
}

func (l *projectLock) Release() {
	if l == nil {
		return
	}
	l.once.Do(func() {
		if l.stop != nil {
			close(l.stop)
			<-l.done
		}
		if l.token != "" {
			if raw, err := os.ReadFile(l.path); err == nil {
				if !strings.Contains(string(raw), "token="+l.token+"\n") {
					return // lock was reclaimed and replaced; do not delete it
				}
			}
		}
		_ = os.Remove(l.path)
	})
}

var errEmptyOutput = errors.New("empty output directory")
