package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config holds runtime settings for the RPM voice webhook service, dialer, and CLI.
type Config struct {
	ListenAddr             string
	DBPath                 string
	ElevenLabsAPIKey       string
	ElevenLabsBaseURL      string
	ElevenLabsAgentID      string
	ElevenLabsPhoneID      string
	WebhookSecret          string
	ToolAuthToken          string
	DialerConcurrency      int
	DialerRatePerSec       float64
	CallWindowStartHour    int
	CallWindowEndHour      int
	OutboundRequestTimeout time.Duration
}

// LoadFromEnv loads configuration from environment variables.
// Secrets and live ElevenLabs identifiers intentionally have no fallback defaults so
// production deployments fail closed when misconfigured.
func LoadFromEnv() (Config, error) {
	concurrency, err := envInt("RPM_DIALER_CONCURRENCY", 4)
	if err != nil {
		return Config{}, err
	}
	ratePerSec, err := envFloat("RPM_DIALER_RATE_PER_SEC", 2.0)
	if err != nil {
		return Config{}, err
	}
	startHour, err := envInt("RPM_CALL_WINDOW_START_HOUR", 8)
	if err != nil {
		return Config{}, err
	}
	endHour, err := envInt("RPM_CALL_WINDOW_END_HOUR", 20)
	if err != nil {
		return Config{}, err
	}

	if concurrency < 1 {
		return Config{}, fmt.Errorf("RPM_DIALER_CONCURRENCY must be >= 1, got %d", concurrency)
	}
	if ratePerSec <= 0 {
		return Config{}, fmt.Errorf("RPM_DIALER_RATE_PER_SEC must be > 0, got %v", ratePerSec)
	}
	if startHour < 0 || startHour > 23 || endHour < 1 || endHour > 24 || startHour >= endHour {
		return Config{}, fmt.Errorf("invalid call window %d..%d", startHour, endHour)
	}

	return Config{
		ListenAddr:             envString("RPM_LISTEN_ADDR", "127.0.0.1:8080"),
		DBPath:                 envString("RPM_DB_PATH", "./rpm-voice.db"),
		ElevenLabsAPIKey:       os.Getenv("ELEVENLABS_API_KEY"),
		ElevenLabsBaseURL:      envString("ELEVENLABS_BASE_URL", "https://api.elevenlabs.io"),
		ElevenLabsAgentID:      os.Getenv("ELEVENLABS_AGENT_ID"),
		ElevenLabsPhoneID:      os.Getenv("ELEVENLABS_PHONE_NUMBER_ID"),
		WebhookSecret:          os.Getenv("ELEVENLABS_WEBHOOK_SECRET"),
		ToolAuthToken:          os.Getenv("TOOL_WEBHOOK_AUTH_TOKEN"),
		DialerConcurrency:      concurrency,
		DialerRatePerSec:       ratePerSec,
		CallWindowStartHour:    startHour,
		CallWindowEndHour:      endHour,
		OutboundRequestTimeout: 15 * time.Second,
	}, nil
}

// ValidateForServe verifies required authentication secrets are set before exposing HTTP webhooks.
func (c Config) ValidateForServe() error {
	if c.WebhookSecret == "" {
		return errors.New("ELEVENLABS_WEBHOOK_SECRET is required for serve")
	}
	if c.ToolAuthToken == "" {
		return errors.New("TOOL_WEBHOOK_AUTH_TOKEN is required for serve")
	}
	return nil
}

// ValidateForLiveDial verifies required ElevenLabs API and telephony identifiers for live dialing.
func (c Config) ValidateForLiveDial() error {
	if c.ElevenLabsAPIKey == "" {
		return errors.New("ELEVENLABS_API_KEY is required for live dialing (pass --dry-run for offline testing)")
	}
	if c.ElevenLabsAgentID == "" {
		return errors.New("ELEVENLABS_AGENT_ID is required for live dialing")
	}
	if c.ElevenLabsPhoneID == "" {
		return errors.New("ELEVENLABS_PHONE_NUMBER_ID is required for live dialing")
	}
	return nil
}

// WithOfflineDemoDefaults returns a copy populated with synthetic local-only identifiers for
// offline simulation and dry-run commands.
func (c Config) WithOfflineDemoDefaults() Config {
	if c.ElevenLabsAgentID == "" {
		c.ElevenLabsAgentID = "agent_rpm_patient_checkin"
	}
	if c.ElevenLabsPhoneID == "" {
		c.ElevenLabsPhoneID = "phnum_demo_twilio"
	}
	if c.WebhookSecret == "" {
		c.WebhookSecret = "offline-demo-webhook-key"
	}
	if c.ToolAuthToken == "" {
		c.ToolAuthToken = "offline-demo-tool-token"
	}
	return c
}

func envString(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) (int, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("parse %s=%q: %w", key, raw, err)
	}
	return v, nil
}

func envFloat(key string, fallback float64) (float64, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, fmt.Errorf("parse %s=%q: %w", key, raw, err)
	}
	return v, nil
}
