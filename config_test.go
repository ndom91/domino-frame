package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfigKeepsItsFrameID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	first, err := OpenConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.FrameID()) != 7 {
		t.Fatalf("frame ID = %q, want 7 characters", first.FrameID())
	}
	second, err := OpenConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if second.FrameID() != first.FrameID() {
		t.Fatalf("frame ID changed from %q to %q", first.FrameID(), second.FrameID())
	}
}

func TestUnreadableConfigIsSetAside(t *testing.T) {
	for _, contents := range []string{`{"frame_id": "orig`, "null", ""} {
		path := filepath.Join(t.TempDir(), "config.json")
		writeFile(t, path, contents)

		config, err := OpenConfig(path)
		if err != nil {
			t.Fatal(err)
		}
		if config.FrameID() == "" {
			t.Fatalf("%q: no new frame ID", contents)
		}
		if kept, err := os.ReadFile(path + ".broken"); err != nil || string(kept) != contents {
			t.Fatalf("%q: set aside %q, err = %v", contents, kept, err)
		}
	}
}

func TestMetricsActiveNeedsCredentials(t *testing.T) {
	config, err := OpenConfig(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	config.Set(map[string]any{"metrics_active": true})
	if config.MetricsActive() {
		t.Fatal("active without credentials")
	}
	config.Set(map[string]any{"api_endpoint": "https://example.com", "api_key": "key"})
	if !config.MetricsActive() {
		t.Fatal("not active with credentials")
	}
}
