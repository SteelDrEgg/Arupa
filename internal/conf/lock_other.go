//go:build !unix && !windows

package conf

import "os"

// tryLock is a no-op on platforms without a supported advisory lock; only the
// in-process mutex applies there.
func tryLock(*os.File) error { return nil }

func unlock(*os.File) error { return nil }
