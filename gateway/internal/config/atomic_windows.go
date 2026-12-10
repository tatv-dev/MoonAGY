//go:build windows

package config

import (
	"errors"
	"math/rand/v2"
	"os"
	"syscall"
	"time"
)

const (
	errSharingViolation syscall.Errno = 32 // ERROR_SHARING_VIOLATION
	errLockViolation    syscall.Errno = 33 // ERROR_LOCK_VIOLATION
)

func isTransientWindowsFileErr(err error) bool {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return false
	}
	return errno == syscall.ERROR_ACCESS_DENIED ||
		errno == errSharingViolation ||
		errno == errLockViolation
}

func windowsRetryDelay(attempt int) time.Duration {
	base := time.Duration(attempt+1) * 2 * time.Millisecond
	if base > 20*time.Millisecond {
		base = 20 * time.Millisecond
	}
	return base + time.Duration(rand.Int64N(int64(base)))
}

// ReplaceFile atomically moves src over dst on Windows, retrying briefly on
// transient NTFS sharing/locking violations and clearing a stray read-only bit.
func ReplaceFile(src, dst string) error {
	const maxAttempts = 25
	var err error
	clearedRO := false
	for attempt := 0; attempt < maxAttempts; attempt++ {
		err = os.Rename(src, dst)
		if err == nil {
			return nil
		}
		if !isTransientWindowsFileErr(err) {
			return err
		}
		if info, statErr := os.Stat(dst); statErr == nil {
			if info.IsDir() {
				return err
			}
			if !clearedRO && info.Mode().Perm()&0o200 == 0 {
				clearedRO = true
				if os.Chmod(dst, 0o600) == nil {
					continue
				}
			}
		}
		time.Sleep(windowsRetryDelay(attempt))
	}
	return err
}
