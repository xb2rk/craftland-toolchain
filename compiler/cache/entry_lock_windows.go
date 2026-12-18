package cache

import (
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

const lockfileExclusiveLock = 0x00000002

var (
	kernel32     = syscall.NewLazyDLL("kernel32.dll")
	lockFileEx   = kernel32.NewProc("LockFileEx")
	unlockFileEx = kernel32.NewProc("UnlockFileEx")
)

func lockFile(f *os.File) error {
	var region syscall.Overlapped
	// OpenFile uses a synchronous handle. With no FAIL_IMMEDIATELY flag
	// the kernel waits for the same exclusive byte range in other handles.
	ok, _, err := lockFileEx.Call(f.Fd(), lockfileExclusiveLock, 0, 1, 0, uintptr(unsafe.Pointer(&region)))
	runtime.KeepAlive(f)
	if ok == 0 {
		return err
	}
	return nil
}

func unlockFile(f *os.File) {
	var region syscall.Overlapped
	_, _, _ = unlockFileEx.Call(f.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(&region)))
	runtime.KeepAlive(f)
}
