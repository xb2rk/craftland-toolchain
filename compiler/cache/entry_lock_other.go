//go:build !windows && !darwin && !dragonfly && !freebsd && !illumos && !linux && !netbsd && !openbsd

package cache

import (
	"errors"
	"os"
)

func lockFile(*os.File) error {
	return errors.New("file locks unavailable on this platform")
}

func unlockFile(*os.File) {}
