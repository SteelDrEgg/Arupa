//go:build !windows

package conf

import "os"

// syncDir flushes the directory entry of a renamed file. It is best effort:
// some filesystems reject fsync on directories.
func syncDir(dir string) {
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = d.Sync()
	_ = d.Close()
}
