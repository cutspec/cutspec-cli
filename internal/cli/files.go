package cli

import (
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// replaceFile writes a file of root through a new file with a random name,
// which it then renames to name. A symlink or a file with loose permissions
// that is already at name is replaced: it is neither followed nor reused.
func replaceFile(root *os.Root, name string, perm os.FileMode, write func(io.Writer) error) (err error) {
	tmp := filepath.Join(filepath.Dir(name), ".cutspec-"+rand.Text()+".part")
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = root.Remove(tmp)
		}
	}()
	if err := errors.Join(write(f), f.Close()); err != nil {
		return err
	}
	return root.Rename(tmp, name)
}

// replaceFileAt is replaceFile for a path whose directory the user chose.
func replaceFileAt(path string, perm os.FileMode, write func(io.Writer) error) error {
	path = filepath.Clean(path)
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer root.Close()
	return replaceFile(root, filepath.Base(path), perm, write)
}
