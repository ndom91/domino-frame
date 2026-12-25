package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math/rand"
	"os"
	"sync"
	"time"
)

// Config is the frame's identity and web app credentials, kept in config.json.
type Config struct {
	path   string
	mu     sync.RWMutex
	values map[string]any
}

// OpenConfig loads the config at path and gives the frame an ID if it has none.
func OpenConfig(path string) (*Config, error) {
	c := &Config{path: path, values: map[string]any{}}

	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		log.Println("No existing config file found, starting fresh")
	case err != nil:
		return nil, fmt.Errorf("read config: %w", err)
	default:
		if err := json.Unmarshal(data, &c.values); err != nil || c.values == nil {
			// Starting fresh gives the frame a new ID, which disconnects it from its
			// photos. Keep the old file so the original ID can be recovered.
			broken := path + ".broken"
			if err := os.Rename(path, broken); err != nil {
				return nil, fmt.Errorf("set aside unreadable config: %w", err)
			}
			log.Printf("Config is unreadable, moved it to %s and starting fresh", broken)
			c.values = map[string]any{}
		}
	}

	now := time.Now().Format(time.RFC3339)
	updates := map[string]any{"last_started_at": now}
	if c.FrameID() == "" {
		updates["frame_id"] = randomString(7)
		updates["created_at"] = now
	}
	if err := c.Set(updates); err != nil {
		// Not fatal: a read-only or full disk shouldn't stop the slideshow.
		log.Printf("Failed to save config: %v", err)
	}
	log.Printf("Using frame ID %s", c.FrameID())
	return c, nil
}

// String returns the value of key, or "" if it is missing or not a string.
func (c *Config) String(key string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	value, _ := c.values[key].(string)
	return value
}

// Set stores the given values and writes the file.
func (c *Config) Set(updates map[string]any) error {
	// Held through the write, so concurrent saves can't interleave on disk.
	c.mu.Lock()
	defer c.mu.Unlock()

	for key, value := range updates {
		c.values[key] = value
	}
	data, err := json.MarshalIndent(c.values, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(c.path, 0600, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

func (c *Config) FrameID() string {
	return c.String("frame_id")
}

// MetricsActive reports whether the web app has accepted this frame's API key.
func (c *Config) MetricsActive() bool {
	c.mu.RLock()
	active := c.values["metrics_active"] == true
	c.mu.RUnlock()
	return active && c.String("api_endpoint") != "" && c.String("api_key") != ""
}

func randomString(length int) string {
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	result := make([]byte, length)
	for i := range result {
		result[i] = charset[rand.Intn(len(charset))]
	}
	return string(result)
}
