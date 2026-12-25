package main

import (
	"io"
	"os"
)

// writeFileAtomic replaces path with whatever write produces, or leaves it
// untouched on failure. The frame loses power without warning, so a file must
// never be visible half-written.
//
// Callers must not write the same path concurrently: the temporary name is fixed
// so an interrupted write is overwritten next time instead of piling up.
func writeFileAtomic(path string, perm os.FileMode, write func(io.Writer) error) (err error) {
	tmpPath := path + ".tmp"
	file, err := os.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			file.Close()
			os.Remove(tmpPath)
		}
	}()

	if err = write(file); err != nil {
		return err
	}
	// A leftover temporary file keeps its old mode, so set it explicitly.
	if err = file.Chmod(perm); err != nil {
		return err
	}
	// Without this the rename can reach the disk before the contents do.
	if err = file.Sync(); err != nil {
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}
