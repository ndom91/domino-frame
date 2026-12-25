package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const (
	syncInterval      = 10 * time.Minute
	s3ListTimeout     = 30 * time.Second
	s3DownloadTimeout = 5 * time.Minute
)

// PhotoStore keeps a local folder in step with the frame's photos in R2.
type PhotoStore struct {
	client  *s3.Client
	bucket  string
	frameID string
	dir     string
}

// newR2Client returns a client for the Cloudflare R2 account in the environment.
func newR2Client() *s3.Client {
	return s3.New(s3.Options{
		Region:       "auto",
		BaseEndpoint: aws.String(fmt.Sprintf("https://%s.r2.cloudflarestorage.com", os.Getenv("CF_ACCOUNT_ID"))),
		Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
			return aws.Credentials{
				AccessKeyID:     os.Getenv("R2_ACCESS_KEY"),
				SecretAccessKey: os.Getenv("R2_SECRET_KEY"),
			}, nil
		}),
	})
}

// Run syncs forever and passes on the photo list after every attempt. The local
// photos come first, so the slideshow starts without waiting for the network.
func (p *PhotoStore) Run(onPhotos func([]string)) {
	publish := func() {
		photos, err := p.Local()
		if err != nil {
			log.Printf("Failed to read photos: %v", err)
			return
		}
		onPhotos(photos)
	}

	publish()
	if p.bucket == "" {
		log.Println("R2_BUCKET_NAME not set, showing local photos only")
		return
	}
	for {
		if err := p.Sync(); err != nil {
			log.Printf("Photo sync failed: %v", err)
		}
		publish()
		time.Sleep(syncInterval)
	}
}

// Local returns the paths of all downloaded photos, sorted.
func (p *PhotoStore) Local() ([]string, error) {
	entries, err := os.ReadDir(p.dir)
	if err != nil {
		return nil, err
	}
	var photos []string
	for _, entry := range entries {
		if !entry.IsDir() && isPhoto(entry.Name()) {
			photos = append(photos, filepath.Join(p.dir, entry.Name()))
		}
	}
	return photos, nil
}

// Sync downloads new photos and deletes the ones removed from the web app.
func (p *PhotoStore) Sync() error {
	remote, err := p.list()
	if err != nil {
		return err
	}
	// An empty listing is far more likely to be a server-side mistake than a
	// deliberate wipe, and deleting everything would leave a blank frame.
	if len(remote) == 0 {
		log.Println("R2 returned no photos, keeping local copies")
		return nil
	}

	for name := range remote {
		path := filepath.Join(p.dir, name)
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			continue
		}
		log.Printf("Downloading %s", name)
		if err := p.download(name, path); err != nil {
			log.Printf("Failed to download %s: %v", name, err)
		}
	}

	local, err := p.Local()
	if err != nil {
		return err
	}
	for _, path := range local {
		if remote[filepath.Base(path)] {
			continue
		}
		log.Printf("Deleting %s", path)
		if err := os.Remove(path); err != nil {
			log.Printf("Failed to delete %s: %v", path, err)
		}
	}
	return nil
}

// list returns the file names of all the frame's photos in R2.
func (p *PhotoStore) list() (map[string]bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), s3ListTimeout)
	defer cancel()

	// The slash matters: without it, frame "abc" would also match "abcd/...".
	prefix := p.frameID + "/"
	names := map[string]bool{}
	pages := s3.NewListObjectsV2Paginator(p.client, &s3.ListObjectsV2Input{
		Bucket: &p.bucket,
		Prefix: &prefix,
	})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("list photos: %w", err)
		}
		for _, object := range page.Contents {
			name := strings.TrimPrefix(aws.ToString(object.Key), prefix)
			if isPhoto(name) && !strings.Contains(name, "/") {
				names[name] = true
			}
		}
	}
	return names, nil
}

func (p *PhotoStore) download(name, path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), s3DownloadTimeout)
	defer cancel()

	object, err := p.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: &p.bucket,
		Key:    aws.String(p.frameID + "/" + name),
	})
	if err != nil {
		return err
	}
	defer object.Body.Close()

	// Sync skips files that already exist, so a partial download would never be
	// repaired.
	return writeFileAtomic(path, 0644, func(w io.Writer) error {
		_, err := io.Copy(w, object.Body)
		return err
	})
}

func isPhoto(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".gif":
		return true
	}
	return false
}
