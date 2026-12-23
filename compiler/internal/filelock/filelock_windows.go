package filelock

import (
	"errors"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	lockfileExclusiveLock   = 0x00000002
	lockfileFailImmediately = 0x00000001
)

const errorLockViolation = syscall.Errno(33)

var (
	kernel32     = syscall.NewLazyDLL("kernel32.dll")
	lockFileEx   = kernel32.NewProc("LockFileEx")
	unlockFileEx = kernel32.NewProc("UnlockFileEx")
)

func tryLock(f *os.File) error {
	var region syscall.Overlapped
	// FAIL_IMMEDIATELY turns contention into an instant
	// ERROR_LOCK_VIOLATION; the caller decides how long to keep polling.
	ok, _, err := lockFileEx.Call(f.Fd(), lockfileExclusiveLock|lockfileFailImmediately, 0, 1, 0, uintptr(unsafe.Pointer(&region)))
	runtime.KeepAlive(f)
	if ok != 0 {
		return nil
	}
	var errno syscall.Errno
	if errors.As(err, &errno) && errno == errorLockViolation {
		return ErrBusy
	}
	return err
}

func unlock(f *os.File) {
	var region syscall.Overlapped
	_, _, _ = unlockFileEx.Call(f.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(&region)))
	runtime.KeepAlive(f)
}
