//go:build !windows

package config

import "os"

// ReplaceFile atomically moves src over dst.
func ReplaceFile(src, dst string) error {
	return os.Rename(src, dst)
}
