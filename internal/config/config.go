package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Config holds the controller configuration.
type Config struct {
	// AllowedNamespaces restricts SecretClaim creation to these namespaces.
	// Empty slice means all namespaces are allowed.
	AllowedNamespaces []string `yaml:"allowedNamespaces"`

	// DefaultCopyAllowedNamespaces defines the default namespaces from which
	// secrets can be copied via the copy generator.
	DefaultCopyAllowedNamespaces []string `yaml:"defaultCopyAllowedNamespaces"`

	// MetricsBindAddress is the address the metrics server binds to.
	MetricsBindAddress string `yaml:"metricsBindAddress"`

	// HealthProbeBindAddress is the address the health probe server binds to.
	HealthProbeBindAddress string `yaml:"healthProbeBindAddress"`

	// LeaderElection enables leader election for the controller.
	LeaderElection bool `yaml:"leaderElection"`
}

// Load reads configuration from a file and returns a Config with defaults applied.
// If configPath is empty, returns Config with default values.
func Load(configPath string) (*Config, error) {
	cfg := &Config{
		MetricsBindAddress:           ":8080",
		HealthProbeBindAddress:       ":8081",
		LeaderElection:               false,
		AllowedNamespaces:            []string{},
		DefaultCopyAllowedNamespaces: []string{},
	}

	// If no config path provided, return defaults
	if configPath == "" {
		return cfg, nil
	}

	// Read the config file
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file %q: %w", configPath, err)
	}

	// Unmarshal YAML into config
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}

	// Apply defaults for unset values
	if cfg.MetricsBindAddress == "" {
		cfg.MetricsBindAddress = ":8080"
	}
	if cfg.HealthProbeBindAddress == "" {
		cfg.HealthProbeBindAddress = ":8081"
	}

	return cfg, nil
}
