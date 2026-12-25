package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os/exec"
	"slices"
	"strings"
	"time"

	"tinygo.org/x/bluetooth"
)

// The web app looks for these exact IDs.
var (
	photoFrameServiceUUID = mustParseUUID("c63dc91d-efa5-43f2-9e26-7d30ae8eb4fc")
	wifiCredentialsUUID   = mustParseUUID("12345678-1234-1234-1234-123456789001")
	frameConfigUUID       = mustParseUUID("12345678-1234-1234-1234-123456789002")
	setupStatusUUID       = mustParseUUID("12345678-1234-1234-1234-123456789003")
	commandUUID           = mustParseUUID("12345678-1234-1234-1234-123456789004")
)

func mustParseUUID(s string) bluetooth.UUID {
	uuid, err := bluetooth.ParseUUID(s)
	if err != nil {
		panic(err)
	}
	return uuid
}

type WiFiCredentials struct {
	SSID     string `json:"ssid"`
	Password string `json:"password"`
}

type FrameConfig struct {
	Name        string `json:"name"`
	APIEndpoint string `json:"api_endpoint"`
	S3Bucket    string `json:"s3_bucket"`
	APIKey      string `json:"api_key"`
}

// SetupServer lets the web app set up the frame over Bluetooth Low Energy: it
// receives the Wi-Fi details and API credentials, then connects and saves them.
type SetupServer struct {
	config       *Config
	onConfigured func() // called after new credentials are saved

	advertisement *bluetooth.Advertisement
	wifiCreds     *WiFiCredentials
	frameConfig   *FrameConfig
}

func NewSetupServer(config *Config) *SetupServer {
	return &SetupServer{config: config}
}

// Start makes the frame visible to the web app and ready for setup.
func (s *SetupServer) Start() error {
	adapter := bluetooth.DefaultAdapter
	if err := adapter.Enable(); err != nil {
		return fmt.Errorf("enable adapter: %w", err)
	}

	writable := func(id bluetooth.UUID, handle func([]byte)) bluetooth.CharacteristicConfig {
		return bluetooth.CharacteristicConfig{
			UUID:  id,
			Flags: bluetooth.CharacteristicWritePermission,
			WriteEvent: func(_ bluetooth.Connection, _ int, value []byte) {
				handle(value)
			},
		}
	}
	err := adapter.AddService(&bluetooth.Service{
		UUID: photoFrameServiceUUID,
		Characteristics: []bluetooth.CharacteristicConfig{
			writable(wifiCredentialsUUID, s.handleWiFiCredentials),
			writable(frameConfigUUID, s.handleFrameConfig),
			writable(commandUUID, s.handleCommand),
			{
				UUID:  setupStatusUUID,
				Value: []byte("Ready for setup"),
				Flags: bluetooth.CharacteristicReadPermission,
			},
		},
	})
	if err != nil {
		return fmt.Errorf("add service: %w", err)
	}

	name := "DominoFrame-" + s.config.FrameID()
	s.advertisement = adapter.DefaultAdvertisement()
	err = s.advertisement.Configure(bluetooth.AdvertisementOptions{
		LocalName:    name,
		ServiceUUIDs: []bluetooth.UUID{photoFrameServiceUUID},
	})
	if err != nil {
		return fmt.Errorf("configure advertisement: %w", err)
	}
	if err := s.advertisement.Start(); err != nil {
		return fmt.Errorf("start advertisement: %w", err)
	}
	log.Printf("BLE setup started, advertising as %s", name)
	return nil
}

// MarkMetricsActive records that the web app accepted the API key, which ends
// Bluetooth setup.
func (s *SetupServer) MarkMetricsActive() {
	if s.config.MetricsActive() {
		return
	}
	if err := s.config.Set(map[string]any{"metrics_active": true}); err != nil {
		log.Printf("Failed to persist active metrics state: %v", err)
		return
	}
	s.stop()
}

func (s *SetupServer) handleWiFiCredentials(data []byte) {
	var creds WiFiCredentials
	if err := json.Unmarshal(data, &creds); err != nil {
		log.Printf("Failed to parse WiFi credentials: %v", err)
		return
	}
	s.wifiCreds = &creds
	log.Printf("WiFi credentials received for %s", creds.SSID)
}

func (s *SetupServer) handleFrameConfig(data []byte) {
	var config FrameConfig
	if err := json.Unmarshal(data, &config); err != nil {
		log.Printf("Failed to parse frame config: %v", err)
		return
	}
	s.frameConfig = &config
	log.Printf("Frame config received for %s", config.Name)
}

func (s *SetupServer) handleCommand(data []byte) {
	command := string(data)
	log.Printf("Received command: %s", command)

	switch command {
	case "complete_setup":
		if err := s.completeSetup(); err != nil {
			log.Printf("Setup failed: %v", err)
			return
		}
		log.Println("Setup complete")
	case "reset":
		s.wifiCreds, s.frameConfig = nil, nil
	case "test_wifi":
		// Succeeds if any of the three gets a reply; a single one is easily lost.
		if err := exec.Command("ping", "-c", "3", "-i", "0.2", "-W", "3", "1.1.1.1").Run(); err != nil {
			log.Println("WiFi test failed: no internet")
			return
		}
		log.Println("WiFi test successful")
	default:
		log.Printf("Unknown command: %s", command)
	}
}

func (s *SetupServer) completeSetup() error {
	// TODO: Give UI feedback to the user on frame
	if s.wifiCreds == nil {
		return errors.New("WiFi credentials missing")
	}
	if s.frameConfig == nil {
		return errors.New("frame configuration missing")
	}
	if err := s.connectToWiFi(); err != nil {
		return fmt.Errorf("connect to WiFi: %w", err)
	}

	// The frame keeps the ID it generated itself, whatever the web app sent.
	err := s.config.Set(map[string]any{
		"frame_name":     s.frameConfig.Name,
		"api_endpoint":   s.frameConfig.APIEndpoint,
		"s3_bucket":      s.frameConfig.S3Bucket,
		"setup_complete": true,
		"setup_time":     time.Now().Format(time.RFC3339),
		"api_key":        s.frameConfig.APIKey,
	})
	if err != nil {
		return fmt.Errorf("save config: %w", err)
	}
	s.onConfigured()
	return nil
}

// connectToWiFi joins the network through NetworkManager.
func (s *SetupServer) connectToWiFi() error {
	ssid, password := s.wifiCreds.SSID, s.wifiCreds.Password
	nmcli := func(args ...string) *exec.Cmd {
		return exec.Command("sudo", append([]string{"nmcli"}, args...)...)
	}

	if nmcli("connection", "show", ssid).Run() == nil { // already known
		if err := nmcli("connection", "modify", ssid, "wifi-sec.psk", password).Run(); err != nil {
			return fmt.Errorf("update password: %w", err)
		}
	} else if err := nmcli("device", "wifi", "connect", ssid, "password", password).Run(); err != nil {
		return err
	}

	time.Sleep(3 * time.Second) // let the connection settle
	output, err := nmcli("-t", "-f", "ACTIVE,SSID", "dev", "wifi").Output()
	if err != nil {
		return fmt.Errorf("check connection: %w", err)
	}
	if !slices.Contains(strings.Split(string(output), "\n"), "yes:"+ssid) {
		return errors.New("not connected")
	}
	return nil
}

func (s *SetupServer) stop() {
	if s.advertisement == nil {
		return
	}
	if err := s.advertisement.Stop(); err != nil {
		log.Printf("Failed to stop BLE advertising: %v", err)
		return
	}
	log.Println("BLE setup ended after metrics activation")
}
