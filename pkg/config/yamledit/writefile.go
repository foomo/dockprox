package yamledit

import (
	"io/fs"
	"os"
	"path/filepath"

	"github.com/pkg/errors"
)

// WriteFile replaces the file at path with data atomically. It follows a
// symlink and replaces its target, so the link stays. The file keeps its
// permission bits; a new file is created with mode 0600.
func WriteFile(path string, data []byte) error {
	target, err := filepath.EvalSymlinks(path)

	mode := fs.FileMode(0o600)

	switch {
	case err == nil:
		info, err := os.Stat(target)
		if err != nil {
			return errors.Wrap(err, "stat")
		}

		mode = info.Mode().Perm()
	case errors.Is(err, fs.ErrNotExist):
		// A dangling symlink would be replaced by a regular file.
		if _, lerr := os.Lstat(path); lerr == nil {
			return errors.Errorf("%s: dangling symlink", path)
		}

		target = path
	default:
		return errors.Wrap(err, "resolve path")
	}

	tmp, err := os.CreateTemp(filepath.Dir(target), "."+filepath.Base(target)+".*.tmp")
	if err != nil {
		return errors.Wrap(err, "create temp file")
	}

	name := tmp.Name()
	if err := writeSync(tmp, data, mode); err != nil {
		_ = os.Remove(name)
		return err
	}

	if err := os.Rename(name, target); err != nil {
		_ = os.Remove(name)
		return errors.Wrap(err, "rename")
	}

	return nil
}

func writeSync(f *os.File, data []byte, mode fs.FileMode) error {
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return errors.Wrap(err, "write")
	}

	if err := f.Chmod(mode); err != nil {
		_ = f.Close()
		return errors.Wrap(err, "chmod")
	}

	if err := f.Sync(); err != nil {
		_ = f.Close()
		return errors.Wrap(err, "sync")
	}

	return errors.Wrap(f.Close(), "close")
}
