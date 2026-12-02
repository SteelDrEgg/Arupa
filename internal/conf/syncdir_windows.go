//go:build windows

package conf

// syncDir is a no-op: Windows cannot fsync directories.
func syncDir(string) {}
