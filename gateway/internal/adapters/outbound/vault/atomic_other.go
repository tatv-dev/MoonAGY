//go:build !windows

package vault

import "os"

// ReplaceFile atomically moves src over dst.
func ReplaceFile(src, dst string) error {
	return os.Rename(src, dst)
}
