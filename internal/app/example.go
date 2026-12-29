package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// writeExample puts data at path unless something is already there.
func writeExample(path string, data []byte) (bool, error) {
	if data == nil {
		return false, nil
	}
	if _, err := os.Lstat(path); err == nil {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = f.Write(data)
	return err == nil, errors.Join(err, f.Close())
}
