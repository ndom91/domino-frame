package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFileAtomicKeepsOldFileOnFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	writeFile(t, path, "old")

	err := writeFileAtomic(path, 0600, func(w io.Writer) error {
		io.WriteString(w, "ne")
		return errors.New("interrupted")
	})
	if err == nil {
		t.Fatal("want an error")
	}
	if data, _ := os.ReadFile(path); string(data) != "old" {
		t.Fatalf("data = %q, want old", data)
	}
	if got := fileNames(t, filepath.Dir(path)); got != "config.json" {
		t.Fatalf("files = %q, want only config.json", got)
	}
}

func TestWriteFileAtomicReplacesFileAndMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	writeFile(t, path, "old")

	err := writeFileAtomic(path, 0600, func(w io.Writer) error {
		_, err := io.WriteString(w, "new")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	info, _ := os.Stat(path)
	if string(data) != "new" || info.Mode().Perm() != 0600 {
		t.Fatalf("data = %q, mode = %v", data, info.Mode().Perm())
	}
}
