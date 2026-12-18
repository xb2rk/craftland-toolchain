package cache

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestConcurrentStoreProcesses(t *testing.T) {
	const rootEnv = "CRAFTLAND_L3_TEST_CHILD_ROOT"
	const keys = 6
	if root := os.Getenv(rootEnv); root != "" {
		var start [1]byte
		if _, err := io.ReadFull(os.Stdin, start[:]); err != nil {
			t.Fatal(err)
		}
		s, err := Open(root)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < keys; i++ {
			b := sampleBundle(t, fmt.Sprintf("process-%d", i))
			if err := s.Put(b); err != nil {
				t.Fatal(err)
			}
			got, hit, err := s.Get(b.Identity)
			if err != nil || !hit || got.Identity != b.Identity {
				t.Fatalf("Get after Put: hit=%t, err=%v", hit, err)
			}
		}
		return
	}

	s, _ := newStore(t)
	// Some keys start cold and some require repair. The competing children
	// must all see a valid entry after their own Put returns.
	for i := 0; i < keys; i += 2 {
		b := sampleBundle(t, fmt.Sprintf("process-%d", i))
		if err := s.Put(b); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(mustEntryDir(t, s, b.Identity), metadataName)
		if err := os.WriteFile(path, []byte("incomplete metadata"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	type child struct {
		cmd   *exec.Cmd
		stdin io.WriteCloser
		log   bytes.Buffer
	}
	children := make([]child, 6)
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for i := range children {
		c := &children[i]
		c.cmd = exec.CommandContext(ctx, executable, "-test.run=^TestConcurrentStoreProcesses$")
		c.cmd.Env = append(os.Environ(), rootEnv+"="+s.Root())
		c.cmd.Stdout, c.cmd.Stderr = &c.log, &c.log
		c.stdin, err = c.cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := c.cmd.Start(); err != nil {
			_ = c.stdin.Close()
			t.Fatal(err)
		}
		defer func() {
			if c.cmd.ProcessState == nil {
				_ = c.stdin.Close()
				_ = c.cmd.Process.Kill()
				_ = c.cmd.Wait()
			}
		}()
	}
	for i := range children {
		c := &children[i]
		if _, err := c.stdin.Write([]byte{1}); err != nil {
			t.Fatal(err)
		}
		if err := c.stdin.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for i := range children {
		c := &children[i]
		if err := c.cmd.Wait(); err != nil {
			t.Errorf("child %d: %v\n%s", i, err, c.log.String())
		}
	}
	stats, err := s.Stats()
	if err != nil || stats.Entries != keys {
		t.Fatalf("after concurrent writes: stats=%+v err=%v", stats, err)
	}
}

func TestIncompleteEntryIsRemovedAndRebuilt(t *testing.T) {
	s, _ := newStore(t)
	b := sampleBundle(t, "incomplete")
	if err := s.Put(b); err != nil {
		t.Fatal(err)
	}
	dir := mustEntryDir(t, s, b.Identity)
	if err := os.Remove(filepath.Join(dir, metadataName)); err != nil {
		t.Fatal(err)
	}
	if _, hit, err := s.Get(b.Identity); err == nil || hit {
		t.Fatalf("incomplete entry: hit=%t err=%v", hit, err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("incomplete entry directory still exists: %v", err)
	}
	if err := s.Put(b); err != nil {
		t.Fatal(err)
	}
	if _, hit, err := s.Get(b.Identity); err != nil || !hit {
		t.Fatalf("rebuilt entry: hit=%t err=%v", hit, err)
	}
}
