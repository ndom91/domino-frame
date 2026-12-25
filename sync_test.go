package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// newTestStore returns a store that syncs from a fake bucket served by handler.
func newTestStore(t *testing.T, handler http.HandlerFunc) *PhotoStore {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	return &PhotoStore{
		bucket:  "bucket",
		frameID: "frame",
		dir:     t.TempDir(),
		client: s3.New(s3.Options{
			BaseEndpoint:     aws.String(server.URL),
			UsePathStyle:     true,
			Region:           "auto",
			Credentials:      aws.AnonymousCredentials{},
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
	store := newTestStore(t, func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, listing())
	})
	writeFile(t, filepath.Join(store.dir, "a.jpg"), "photo")

	if err := store.Sync(); err != nil {
		t.Fatal(err)
	}
	if got := fileNames(t, store.dir); got != "a.jpg" {
		t.Fatalf("files = %q, want a.jpg", got)
	}
}

func TestSyncDownloadsNewAndRemovesDeletedPhotos(t *testing.T) {
	store := newTestStore(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("list-type") {
			io.WriteString(w, listing("frame/new.jpg"))
			return
		}
		io.WriteString(w, "photo")
	})
	writeFile(t, filepath.Join(store.dir, "deleted.jpg"), "photo")

	if err := store.Sync(); err != nil {
		t.Fatal(err)
	}
	if got := fileNames(t, store.dir); got != "new.jpg" {
		t.Fatalf("files = %q, want new.jpg", got)
	}
}

func TestInterruptedDownloadIsRetried(t *testing.T) {
	interrupt := true
	store := newTestStore(t, func(w http.ResponseWriter, r *http.Request) {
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

	store.Sync()
	if got := fileNames(t, store.dir); got != "" {
		t.Fatalf("files after interrupted download = %q, want none", got)
	}

	interrupt = false
	store.Sync()
	data, err := os.ReadFile(filepath.Join(store.dir, "a.jpg"))
	if err != nil || string(data) != "whole photo" {
		t.Fatalf("after retry: data = %q, err = %v", data, err)
	}
}

func TestSyncReadsEveryPageOfTheFramesOwnFolder(t *testing.T) {
	store := newTestStore(t, func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if !query.Has("list-type") {
			io.WriteString(w, "photo")
			return
		}
		if got := query.Get("prefix"); got != "frame/" {
			t.Errorf("prefix = %q, want frame/", got)
		}
		if query.Get("continuation-token") == "" {
			io.WriteString(w, "<ListBucketResult><IsTruncated>true</IsTruncated><NextContinuationToken>2</NextContinuationToken>"+
				"<Contents><Key>frame/a.jpg</Key></Contents></ListBucketResult>")
			return
		}
		io.WriteString(w, listing("frame/b.jpg", "frame/nested/c.jpg", "frame/notes.txt"))
	})

	if err := store.Sync(); err != nil {
		t.Fatal(err)
	}
	if got := fileNames(t, store.dir); got != "a.jpg,b.jpg" {
		t.Fatalf("files = %q, want a.jpg,b.jpg", got)
	}
}

func TestFailedListingDeletesNothing(t *testing.T) {
	store := newTestStore(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	writeFile(t, filepath.Join(store.dir, "a.jpg"), "photo")

	if err := store.Sync(); err == nil {
		t.Fatal("want an error")
	}
	if got := fileNames(t, store.dir); got != "a.jpg" {
		t.Fatalf("files = %q, want a.jpg", got)
	}
}
