//go:build !windows && !darwin && !dragonfly && !freebsd && !illumos && !linux && !netbsd && !openbsd

package filelock

import (
	"errors"
	"os"
)

func tryLock(*os.File) error {
	return errors.New("file locks unavailable on this platform")
}

func unlock(*os.File) {}
