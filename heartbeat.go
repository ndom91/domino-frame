package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const heartbeatInterval = time.Minute

// Heartbeat tells the web app that the frame is alive and what it is showing.
type Heartbeat struct {
	config     *Config
	slideshow  *Slideshow
	dir        string // any path on the disk whose free space is reported
	client     http.Client
	sendNow    chan struct{}
	onAccepted func()
}

func NewHeartbeat(config *Config, slideshow *Slideshow, dir string, onAccepted func()) *Heartbeat {
	return &Heartbeat{
		config:     config,
		slideshow:  slideshow,
		dir:        dir,
		client:     http.Client{Timeout: 10 * time.Second},
		sendNow:    make(chan struct{}, 1),
		onAccepted: onAccepted,
	}
}

// Trigger sends a heartbeat now instead of at the next interval.
func (h *Heartbeat) Trigger() {
	select {
	case h.sendNow <- struct{}{}:
	default: // one is already waiting
	}
}

func (h *Heartbeat) Run() {
	ticker := time.NewTicker(heartbeatInterval)
	for {
		if err := h.send(); err != nil {
			log.Printf("Failed to report heartbeat: %v", err)
		}
		select {
		case <-ticker.C:
		case <-h.sendNow:
		}
	}
}

func (h *Heartbeat) send() error {
	endpoint, key := h.config.String("api_endpoint"), h.config.String("api_key")
	if endpoint == "" || key == "" {
		return nil // not set up yet
	}
	if !strings.HasPrefix(endpoint, "https://") {
		return errors.New("API endpoint must use HTTPS")
	}

	total, available := diskSpace(h.dir)
	report := map[string]any{
		"uptimeSeconds":         hostUptimeSeconds(),
		"storageTotalBytes":     total,
		"storageAvailableBytes": available,
	}
	if photo := h.slideshow.Current(); photo != "" {
		report["activeImage"] = filepath.Base(photo)
	}
	body, err := json.Marshal(report)
	if err != nil {
		return err
	}

	url := strings.TrimRight(endpoint, "/") + "/api/frames/heartbeat"
	request, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+key)
	request.Header.Set("Content-Type", "application/json")

	response, err := h.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		return fmt.Errorf("unexpected status %s", response.Status)
	}
	h.onAccepted()
	return nil
}

func hostUptimeSeconds() uint64 {
	contents, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	uptime, _, _ := strings.Cut(string(contents), " ")
	seconds, err := strconv.ParseFloat(uptime, 64)
	if err != nil {
		return 0
	}
	return uint64(seconds)
}

func diskSpace(path string) (total, available uint64) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return 0, 0
	}
	return stat.Blocks * uint64(stat.Bsize), stat.Bavail * uint64(stat.Bsize)
}
