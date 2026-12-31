package studiowrap

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// projectLock is a single-writer file lock serializing compiles
// of one project (Studio can overlap invocations; two publishes
// into one output tree must never interleave).
type projectLock struct {
	path string
}

// lockNameForPath derives a stable lock file name for a project
// root: sanitized basename plus a short digest of the absolute
// path (two projects sharing a basename stay distinct).
func lockNameForPath(rootAbs string) string {
	sum := sha256.Sum256([]byte(rootAbs))
	base := filepath.Base(rootAbs)
	base = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' {
			return '-'
		}
		return r
	}, base)
	if base == "" || base == "." {
		base = "project"
	}
	return base + "-" + hex.EncodeToString(sum[:])[:8] + ".lock"
}

// acquireProjectLock creates the lock file exclusively, polling
// until timeout. A lock older than the timeout is stolen
// (its holder presumably died; a stuck lock must not wedge the
// editor forever).
func acquireProjectLock(path string, timeout, poll time.Duration) (*projectLock, error) {
	if poll <= 0 {
		poll = 100 * time.Millisecond
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(timeout)
	for {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			fmt.Fprintf(f, "%d %s\n", os.Getpid(), time.Now().UTC().Format(time.RFC3339))
			_ = f.Close()
			return &projectLock{path: path}, nil
		}
		if !os.IsExist(err) {
			return nil, err
		}
		if st, serr := os.Stat(path); serr == nil && time.Since(st.ModTime()) > timeout {
			_ = os.Remove(path) // stale: steal and retry immediately
			continue
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("lock %s held beyond %s", path, timeout)
		}
		time.Sleep(poll)
	}
}

// Release removes the lock file (best-effort).
func (l *projectLock) Release() {
	if l != nil && l.path != "" {
		_ = os.Remove(l.path)
	}
}
