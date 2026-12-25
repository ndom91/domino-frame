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

	adapter       *bluetooth.Adapter
	advertisement *bluetooth.Advertisement
	wifiCreds     *WiFiCredentials
	frameConfig   *FrameConfig

	wifiChar   bluetooth.Characteristic
	configChar bluetooth.Characteristic
	statusChar bluetooth.Characteristic
	cmdChar    bluetooth.Characteristic
}

func NewSetupServer(config *Config) *SetupServer {
	return &SetupServer{config: config}
}

func (s *SetupServer) Start() error {
	s.adapter = bluetooth.DefaultAdapter

	err := s.adapter.Enable()
	if err != nil {
		return fmt.Errorf("failed to enable BLE adapter: %v", err)
	}

	err = s.adapter.AddService(&bluetooth.Service{
		UUID: photoFrameServiceUUID,
		Characteristics: []bluetooth.CharacteristicConfig{
			{
				Handle: &s.wifiChar,
				UUID:   wifiCredentialsUUID,
				Flags:  bluetooth.CharacteristicWritePermission,
				WriteEvent: func(client bluetooth.Connection, offset int, value []byte) {
					s.handleWiFiCredentials(value)
				},
			},
			{
				Handle: &s.configChar,
				UUID:   frameConfigUUID,
				Flags:  bluetooth.CharacteristicWritePermission,
				WriteEvent: func(client bluetooth.Connection, offset int, value []byte) {
					s.handleFrameConfig(value)
				},
			},
			{
				Handle: &s.statusChar,
				UUID:   setupStatusUUID,
				Value:  []byte("Ready for setup"),
				Flags:  bluetooth.CharacteristicReadPermission,
			},
			{
				Handle: &s.cmdChar,
				UUID:   commandUUID,
				Flags:  bluetooth.CharacteristicWritePermission,
				WriteEvent: func(client bluetooth.Connection, offset int, value []byte) {
					s.handleCommand(value)
				},
			},
		},
	})
	if err != nil {
		return fmt.Errorf("failed to add service: %v", err)
	}

	// Start advertising
	adv := s.adapter.DefaultAdvertisement()
	s.advertisement = adv
	err = adv.Configure(bluetooth.AdvertisementOptions{
		LocalName:    "DominoFrame-" + s.config.FrameID(),
		ServiceUUIDs: []bluetooth.UUID{photoFrameServiceUUID},
	})
	if err != nil {
		return fmt.Errorf("failed to configure advertisement: %v", err)
	}

	err = adv.Start()
	if err != nil {
		return fmt.Errorf("failed to start advertisement: %v", err)
	}

	log.Printf("BLE GATT server started, advertising as DominoFrame-%s", s.config.FrameID())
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
		if err := exec.Command("ping", "-c", "1", "-W", "3", "1.1.1.1").Run(); err != nil {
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

func (s *SetupServer) connectToWiFi() error {
	// Use NetworkManager CLI (nmcli) - more reliable than wpa_cli
	// First, check if the network already exists
	cmd := exec.Command("sudo", "nmcli", "connection", "show", s.wifiCreds.SSID)
	if err := cmd.Run(); err == nil {
		// Connection exists, just modify it
		cmd = exec.Command("sudo", "nmcli", "connection", "modify", s.wifiCreds.SSID,
			"wifi-sec.psk", s.wifiCreds.Password)
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("failed to modify existing connection: %v", err)
		}
	} else {
		// Create new connection
		cmd = exec.Command("sudo", "nmcli", "device", "wifi", "connect", s.wifiCreds.SSID,
			"password", s.wifiCreds.Password)
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("failed to connect to WiFi: %v", err)
		}
	}

	// Wait a moment for connection to establish
	time.Sleep(3 * time.Second)

	// Verify connection
	cmd = exec.Command("sudo", "nmcli", "-t", "-f", "ACTIVE,SSID", "dev", "wifi")
	output, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("failed to verify connection: %v", err)
	}

	if !slices.Contains(strings.Split(string(output), "\n"), "yes:"+s.wifiCreds.SSID) {
		return errors.New("connection verification failed")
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
