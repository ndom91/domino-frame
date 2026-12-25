// Domino Frame shows a slideshow of photos managed in Domino Frame Web.
package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"time"

	"github.com/joho/godotenv"
)

const (
	photoInterval = 10 * time.Second

	// Large photos need a lot of memory for a moment. Without a limit, Go lets the
	// leftovers pile up to nearly half of a 1 GB Pi before it cleans up.
	memoryLimit = 200 << 20
)

func main() {
	windowed := flag.Bool("windowed", false, "run in a window, for development")
	showStats := flag.Bool("stats", false, "log the frame rate every 10 seconds")
	flag.Parse()
	debug.SetMemoryLimit(memoryLimit)
	godotenv.Load() // optional, for development

	// Config and photos live next to the executable.
	executable, err := os.Executable()
	if err != nil {
		log.Fatalf("Failed to find the executable's folder: %v", err)
	}
	home := filepath.Dir(executable)

	config, err := OpenConfig(filepath.Join(home, "config.json"))
	if err != nil {
		log.Fatalf("Failed to open config: %v", err)
	}
	photosDir := filepath.Join(home, "images", config.FrameID())
	if err := os.MkdirAll(photosDir, 0755); err != nil {
		log.Printf("Failed to create %s: %v", photosDir, err)
	}

	slideshow := NewSlideshow(photoInterval)
	photos := &PhotoStore{
		client:  newR2Client(),
		bucket:  os.Getenv("R2_BUCKET_NAME"),
		frameID: config.FrameID(),
		dir:     photosDir,
	}
	setup := NewSetupServer(config)
	heartbeat := NewHeartbeat(config, slideshow, photosDir, setup.MarkMetricsActive)
	setup.onConfigured = heartbeat.Trigger

	if config.MetricsActive() {
		log.Println("Skipping BLE setup; metrics are already active")
	} else if err := setup.Start(); err != nil {
		log.Fatalf("Failed to start BLE server: %v", err)
	}

	go photos.Run(slideshow.SetPhotos)
	go heartbeat.Run()

	pan := os.Getenv("PAN") != "off"
	if err := NewRenderer(slideshow, pan, *showStats).Run(*windowed); err != nil {
		log.Fatalf("Display failed: %v", err)
	}
}
