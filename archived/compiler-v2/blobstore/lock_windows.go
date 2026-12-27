//go:build windows

package blobstore

import (
	"os"
	"syscall"
	"unsafe"
)

// tryLock acquires a non-blocking exclusive OS lock on an open file handle.
// The kernel releases it when the handle closes (including process death).
func tryLock(f *os.File) (bool, error) {
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")
	const lockfileExclusiveLock = 0x00000002
	const lockfileFailImmediately = 0x00000001
	var overlapped syscall.Overlapped
	r1, _, e1 := proc.Call(
		f.Fd(),
		uintptr(lockfileExclusiveLock|lockfileFailImmediately),
		0,
		1, 0,
		uintptr(unsafe.Pointer(&overlapped)),
	)
	if r1 == 0 {
		if e1 == syscall.Errno(33) { // ERROR_LOCK_VIOLATION
			return false, nil
		}
		return false, e1
	}
	return true, nil
}

func unlock(f *os.File) error {
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("UnlockFileEx")
	var overlapped syscall.Overlapped
	r1, _, e1 := proc.Call(f.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(&overlapped)))
	if r1 == 0 {
		return e1
	}
	return nil
}
