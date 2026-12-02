package conf

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"arupa/internal/errs"
)

func readConfigLocked() ([]byte, error) {
	if strings.TrimSpace(configState.path) == "" {
		return nil, errs.New(errs.KindInternal, CodeIO, "configuration path is not set")
	}
	source, err := os.ReadFile(configState.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ioError("configuration file does not exist", err)
	} else if err != nil {
		return nil, ioError("failed to read configuration file", err)
	}
	return source, nil
}

// persistLocked atomically replaces the config file with source.
func persistLocked(source []byte) error {
	if err := writeFileAtomic(configState.path, source); err != nil {
		return ioError("failed to write configuration file", err)
	}
	return nil
}

// writeFileAtomic writes data to a temporary file in the target directory and
// renames it over path, so readers see either the old or the new contents.
func writeFileAtomic(path string, data []byte) (err error) {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if err = tmp.Chmod(0o600); err != nil {
		return err
	}
	if _, err = tmp.Write(data); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	syncDir(dir)
	return nil
}
