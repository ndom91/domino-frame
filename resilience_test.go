package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// newTestFrame returns a frame that syncs from a fake bucket served by handler.
func newTestFrame(t *testing.T, handler http.HandlerFunc) *PhotoFrame {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	a := test.NewApp()
	t.Cleanup(a.Quit)

	return &PhotoFrame{
		app:        a,
		window:     a.NewWindow("test"),
		bucketName: "bucket",
		frameId:    "frame",
		imagesDir:  t.TempDir(),
		s3Client: s3.New(s3.Options{
			BaseEndpoint:     aws.String(server.URL),
			UsePathStyle:     true,
			Region:           "auto",
			Credentials:      credentials.NewStaticCredentialsProvider("key", "secret", ""),
			RetryMaxAttempts: 1,
		}),
	}
}

func listing(keys ...string) string {
	var contents strings.Builder
	for _, key := range keys {
		fmt.Fprintf(&contents, "<Contents><Key>%s</Key></Contents>", key)
	}
	return "<ListBucketResult>" + contents.String() + "</ListBucketResult>"
}

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
}

func fileNames(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return strings.Join(names, ",")
}

func TestSyncKeepsLocalPhotosWhenListingIsEmpty(t *testing.T) {
	pf := newTestFrame(t, func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, listing())
	})
	writeFile(t, filepath.Join(pf.imagesDir, "a.jpg"), "photo")

	if err := pf.syncS3Images(); err != nil {
		t.Fatal(err)
	}
	if got := fileNames(t, pf.imagesDir); got != "a.jpg" {
		t.Fatalf("files = %q, want a.jpg", got)
	}
}

func TestSyncDownloadsNewAndRemovesDeletedPhotos(t *testing.T) {
	pf := newTestFrame(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("list-type") {
			io.WriteString(w, listing("frame/new.jpg"))
			return
		}
		io.WriteString(w, "photo")
	})
	writeFile(t, filepath.Join(pf.imagesDir, "deleted.jpg"), "photo")

	if err := pf.syncS3Images(); err != nil {
		t.Fatal(err)
	}
	if got := fileNames(t, pf.imagesDir); got != "new.jpg" {
		t.Fatalf("files = %q, want new.jpg", got)
	}
}

func TestInterruptedDownloadIsRetried(t *testing.T) {
	interrupt := true
	pf := newTestFrame(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("list-type") {
			io.WriteString(w, listing("frame/a.jpg"))
			return
		}
		if interrupt {
			// Promises more than it sends, like a connection dropped midway.
			w.Header().Set("Content-Length", "100")
			io.WriteString(w, "half")
			return
		}
		io.WriteString(w, "whole photo")
	})

	pf.syncS3Images()
	if got := fileNames(t, pf.imagesDir); got != "" {
		t.Fatalf("files after interrupted download = %q, want none", got)
	}

	interrupt = false
	pf.syncS3Images()
	data, err := os.ReadFile(filepath.Join(pf.imagesDir, "a.jpg"))
	if err != nil || string(data) != "whole photo" {
		t.Fatalf("after retry: data = %q, err = %v", data, err)
	}
}

func TestNoPhotosDoesNotExit(t *testing.T) {
	pf := &PhotoFrame{imagesDir: t.TempDir()}
	if err := pf.loadLocalImages(); err != nil {
		t.Fatal(err)
	}
}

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
