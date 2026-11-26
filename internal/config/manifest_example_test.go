package config

import (
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestManifestConfigMapLoads makes sure manifests/configmap.yaml (B11's
// example config, shipped to operators) actually parses and validates
// through Load - a change to the schema that silently breaks the shipped
// example wouldn't otherwise be caught.
func TestManifestConfigMapLoads(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "manifests", "configmap.yaml"))
	if err != nil {
		t.Fatalf("read manifests/configmap.yaml: %v", err)
	}

	var cm struct {
		Data map[string]string `yaml:"data"`
	}
	if err := yaml.Unmarshal(raw, &cm); err != nil {
		t.Fatalf("unmarshal configmap.yaml: %v", err)
	}
	configYAML, ok := cm.Data["config.yaml"]
	if !ok {
		t.Fatal(`configmap.yaml has no data["config.yaml"] key`)
	}

	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(configYAML), 0o600); err != nil {
		t.Fatalf("write extracted config: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load(manifests/configmap.yaml example): %v", err)
	}
	if cfg.Bao.Address == "" {
		t.Error("expected bao.address to be set in the example config")
	}
}
