package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// DefaultPort is the service's listening port, used consistently
// across configuration defaults, the HTTP server, the Dockerfile,
// and the README.
const DefaultPort = "45932"

// Config holds all runtime configuration for the service.
type Config struct {
	Port                string        `json:"port"`
	ConfirmationTimeout time.Duration `json:"confirmation_timeout"`
	PaymentMaxRetries   int           `json:"payment_max_retries"`
	ScanInterval        time.Duration `json:"scan_interval"`
	ShutdownTimeout     time.Duration `json:"shutdown_timeout"`
}

// Default returns the production default configuration.
func Default() Config {
	return Config{
		Port:                DefaultPort,
		ConfirmationTimeout: 30 * time.Minute,
		PaymentMaxRetries:   3,
		ScanInterval:        10 * time.Second,
		ShutdownTimeout:     15 * time.Second,
	}
}

// Load reads configuration from environment variables, falling back
// to defaults for any value that is missing or invalid.
func Load() (Config, error) {
	c := Default()

	if v := os.Getenv("TRUSTDIST_PORT"); v != "" {
		if _, err := strconv.Atoi(v); err != nil {
			return c, fmt.Errorf("TRUSTDIST_PORT must be numeric, got %q: %w", v, err)
		}
		c.Port = v
	}

	if v := os.Getenv("TRUSTDIST_CONFIRMATION_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return c, fmt.Errorf("invalid TRUSTDIST_CONFIRMATION_TIMEOUT: %w", err)
		}
		if d <= 0 {
			return c, fmt.Errorf("TRUSTDIST_CONFIRMATION_TIMEOUT must be positive")
		}
		c.ConfirmationTimeout = d
	}

	if v := os.Getenv("TRUSTDIST_PAYMENT_MAX_RETRIES"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return c, fmt.Errorf("invalid TRUSTDIST_PAYMENT_MAX_RETRIES: %w", err)
		}
		if n < 1 {
			return c, fmt.Errorf("TRUSTDIST_PAYMENT_MAX_RETRIES must be >= 1")
		}
		c.PaymentMaxRetries = n
	}

	if v := os.Getenv("TRUSTDIST_SCAN_INTERVAL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return c, fmt.Errorf("invalid TRUSTDIST_SCAN_INTERVAL: %w", err)
		}
		if d <= 0 {
			return c, fmt.Errorf("TRUSTDIST_SCAN_INTERVAL must be positive")
		}
		c.ScanInterval = d
	}

	if v := os.Getenv("TRUSTDIST_SHUTDOWN_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return c, fmt.Errorf("invalid TRUSTDIST_SHUTDOWN_TIMEOUT: %w", err)
		}
		if d <= 0 {
			return c, fmt.Errorf("TRUSTDIST_SHUTDOWN_TIMEOUT must be positive")
		}
		c.ShutdownTimeout = d
	}

	return c, nil
}
