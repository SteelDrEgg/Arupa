package conf

import (
	"errors"
	"os"
	"time"

	"arupa/internal/errs"
)

const (
	lockPollInterval = 50 * time.Millisecond
	lockTimeout      = 10 * time.Second
)

var errLockBusy = errors.New("lock is held by another process")

// lockConfigFile takes an exclusive advisory lock on path+".lock" and returns
// its release function. The lock file is created if missing and never deleted.
// The lock serializes read-modify-write cycles across processes; plain reads
// need no lock because the config file is replaced atomically.
func lockConfigFile(path string) (release func(), err error) {
	file, err := os.OpenFile(path+".lock", os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, ioError("failed to open configuration lock file", err)
	}
	deadline := time.Now().Add(lockTimeout)
	for {
		err := tryLock(file)
		if err == nil {
			return func() {
				_ = unlock(file)
				_ = file.Close()
			}, nil
		}
		if !errors.Is(err, errLockBusy) {
			_ = file.Close()
			return nil, ioError("failed to lock configuration file", err)
		}
		if time.Now().After(deadline) {
			_ = file.Close()
			return nil, errs.New(errs.KindUnavailable, CodeLocked, "configuration file is locked by another process")
		}
		time.Sleep(lockPollInterval)
	}
}
