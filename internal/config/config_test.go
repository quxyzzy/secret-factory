package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load() with empty path should not error: %v", err)
	}

	if cfg.MetricsBindAddress != ":8080" {
		t.Errorf("MetricsBindAddress: got %q, want %q", cfg.MetricsBindAddress, ":8080")
	}
	if cfg.HealthProbeBindAddress != ":8081" {
		t.Errorf("HealthProbeBindAddress: got %q, want %q", cfg.HealthProbeBindAddress, ":8081")
	}
	if cfg.LeaderElection != false {
		t.Errorf("LeaderElection: got %v, want false", cfg.LeaderElection)
	}
	if len(cfg.AllowedNamespaces) != 0 {
		t.Errorf("AllowedNamespaces: got %v, want empty", cfg.AllowedNamespaces)
	}
}

func TestLoadFromFile(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")

	configYAML := `metricsBindAddress: ":9090"
healthProbeBindAddress: ":9091"
leaderElection: true
allowedNamespaces:
  - default
  - kube-system
defaultCopyAllowedNamespaces:
  - default
  - secretfactory-system
`

	if err := os.WriteFile(configPath, []byte(configYAML), 0600); err != nil {
		t.Fatalf("Failed to write temp config file: %v", err)
	}

	cfg, err := Load(configPath)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}

	if cfg.MetricsBindAddress != ":9090" {
		t.Errorf("MetricsBindAddress: got %q, want %q", cfg.MetricsBindAddress, ":9090")
	}
	if cfg.HealthProbeBindAddress != ":9091" {
		t.Errorf("HealthProbeBindAddress: got %q, want %q", cfg.HealthProbeBindAddress, ":9091")
	}
	if cfg.LeaderElection != true {
		t.Errorf("LeaderElection: got %v, want true", cfg.LeaderElection)
	}
	if len(cfg.AllowedNamespaces) != 2 || cfg.AllowedNamespaces[0] != "default" || cfg.AllowedNamespaces[1] != "kube-system" {
		t.Errorf("AllowedNamespaces: got %v, want [default kube-system]", cfg.AllowedNamespaces)
	}
	if len(cfg.DefaultCopyAllowedNamespaces) != 2 || cfg.DefaultCopyAllowedNamespaces[0] != "default" || cfg.DefaultCopyAllowedNamespaces[1] != "secretfactory-system" {
		t.Errorf("DefaultCopyAllowedNamespaces: got %v, want [default secretfactory-system]", cfg.DefaultCopyAllowedNamespaces)
	}
}

func TestLoadFileNotFound(t *testing.T) {
	_, err := Load("/nonexistent/config.yaml")
	if err == nil {
		t.Errorf("Load() with nonexistent file should error")
	}
}

func TestLoadPartialConfig(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")

	configYAML := `leaderElection: true
allowedNamespaces:
  - restricted-ns
`

	if err := os.WriteFile(configPath, []byte(configYAML), 0600); err != nil {
		t.Fatalf("Failed to write temp config file: %v", err)
	}

	cfg, err := Load(configPath)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}

	// Check that defaults are applied for unset values
	if cfg.MetricsBindAddress != ":8080" {
		t.Errorf("MetricsBindAddress should use default: got %q, want %q", cfg.MetricsBindAddress, ":8080")
	}
	if cfg.HealthProbeBindAddress != ":8081" {
		t.Errorf("HealthProbeBindAddress should use default: got %q, want %q", cfg.HealthProbeBindAddress, ":8081")
	}
	if cfg.LeaderElection != true {
		t.Errorf("LeaderElection: got %v, want true", cfg.LeaderElection)
	}
	if len(cfg.AllowedNamespaces) != 1 || cfg.AllowedNamespaces[0] != "restricted-ns" {
		t.Errorf("AllowedNamespaces: got %v, want [restricted-ns]", cfg.AllowedNamespaces)
	}
}
