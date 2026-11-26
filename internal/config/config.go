package config

import (
	"fmt"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// BaoConfig holds OpenBao connection settings used by the operator identity session.
type BaoConfig struct {
	Address    string `yaml:"address"`
	Role       string `yaml:"role"`
	TokenPath  string `yaml:"tokenPath"`
	CACertPath string `yaml:"caCertPath"`
	Namespace  string `yaml:"namespace"`
}

// CopyPolicy maps a claim namespace to the source namespaces it may copy from.
type CopyPolicy map[string][]string

// BaoPolicy governs which Bao paths a claim namespace may read.
type BaoPolicy struct {
	DefaultPathPrefix string              `yaml:"defaultPathPrefix"`
	Paths             map[string][]string `yaml:"paths"`
}

// DcrProvider describes one OAuth2 dynamic-client-registration target.
type DcrProvider struct {
	Name              string   `yaml:"name"`
	URL               string   `yaml:"url"`
	RegistrationPath  string   `yaml:"registrationPath"`
	TokenBaoPath      string   `yaml:"tokenBaoPath"`
	TokenBaoKey       string   `yaml:"tokenBaoKey"`
	AllowedNamespaces []string `yaml:"allowedNamespaces"`
}

// DcrPolicy holds the configured DCR providers.
type DcrPolicy struct {
	Providers []DcrProvider `yaml:"providers"`
}

// Policy holds server-side, admin-controlled policy keyed by claim namespace.
type Policy struct {
	Copy CopyPolicy `yaml:"copy"`
	Bao  BaoPolicy  `yaml:"bao"`
	Dcr  DcrPolicy  `yaml:"dcr"`
}

// ProviderConfig configures the CSI provider's live-from-Bao mode.
type ProviderConfig struct {
	BaoRoles map[string]string `yaml:"baoRoles"`
}

// Config holds the controller configuration.
type Config struct {
	MetricsBindAddress      string         `yaml:"metricsBindAddress"`
	MetricsSecure           *bool          `yaml:"metricsSecure"`
	HealthProbeBindAddress  string         `yaml:"healthProbeBindAddress"`
	LeaderElection          bool           `yaml:"leaderElection"`
	AllowedNamespaces       []string       `yaml:"allowedNamespaces"`
	DeniedNamespaces        []string       `yaml:"deniedNamespaces"`
	RefreshInterval         time.Duration  `yaml:"refreshInterval"`
	ReconcileTimeout        time.Duration  `yaml:"reconcileTimeout"`
	MaxConcurrentReconciles int            `yaml:"maxConcurrentReconciles"`
	Bao                     BaoConfig      `yaml:"bao"`
	Policy                  Policy         `yaml:"policy"`
	Provider                ProviderConfig `yaml:"provider"`
}

const defaultBaoPathPrefix = "kv/data/{namespace}/"

func boolPtr(b bool) *bool { return &b }

// IsMetricsSecure reports whether the controller's metrics endpoint should be
// served with authn/authz (the default). Unset in the config file means true.
func (c *Config) IsMetricsSecure() bool {
	return c.MetricsSecure == nil || *c.MetricsSecure
}

func defaultDeniedNamespaces() []string {
	return []string{"kube-system", "kube-public", "kube-node-lease", "secretfactory-system"}
}

// reservedBaoPrefixes are always denied regardless of policy configuration.
var reservedBaoPrefixes = []string{"auth/", "sys/", "identity/", "cubbyhole/"}

func defaultConfig() *Config {
	return &Config{
		MetricsBindAddress:      ":8080",
		MetricsSecure:           boolPtr(true),
		HealthProbeBindAddress:  ":8081",
		LeaderElection:          false,
		AllowedNamespaces:       []string{},
		DeniedNamespaces:        defaultDeniedNamespaces(),
		RefreshInterval:         time.Hour,
		ReconcileTimeout:        30 * time.Second,
		MaxConcurrentReconciles: 2,
		Bao: BaoConfig{
			Address:   "https://openbao.openbao.svc.cluster.local:8200",
			Role:      "secretfactory",
			TokenPath: "/var/run/secrets/bao/token",
		},
		Policy: Policy{
			Bao: BaoPolicy{
				DefaultPathPrefix: defaultBaoPathPrefix,
			},
		},
	}
}

// Load reads configuration from a file and returns a Config with defaults applied.
// If configPath is empty, returns Config with default values.
// Fields absent from the YAML document keep their defaults (yaml.Unmarshal only
// overwrites keys present in the document); fields explicitly present (even as an
// empty list/string) override the default, so callers can distinguish "unset" from
// "set to empty".
func Load(configPath string) (*Config, error) {
	cfg := defaultConfig()

	if configPath == "" {
		return cfg, nil
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file %q: %w", configPath, err)
	}

	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}

	if err := validate(cfg); err != nil {
		return nil, err
	}

	return cfg, nil
}

func validate(cfg *Config) error {
	if cfg.RefreshInterval < time.Minute {
		return fmt.Errorf("refreshInterval must be at least 1m, got %s", cfg.RefreshInterval)
	}

	seen := make(map[string]bool, len(cfg.Policy.Dcr.Providers))
	for _, p := range cfg.Policy.Dcr.Providers {
		if seen[p.Name] {
			return fmt.Errorf("duplicate dcr provider name %q", p.Name)
		}
		seen[p.Name] = true
		if !strings.HasPrefix(p.URL, "https://") {
			return fmt.Errorf("dcr provider %q url must use https://, got %q", p.Name, p.URL)
		}
	}

	for ns, paths := range cfg.Policy.Bao.Paths {
		for _, path := range paths {
			if _, err := NormalizeBaoPath(path); err != nil {
				return fmt.Errorf("policy.bao.paths[%s]: %w", ns, err)
			}
		}
	}

	return nil
}

// NormalizeBaoPath validates a Bao path for use in policy checks. It rejects
// empty paths, ".." traversal, "//" double slashes, a leading "/", and paths
// under reserved Bao mounts (auth/, sys/, identity/, cubbyhole/).
func NormalizeBaoPath(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("bao path must not be empty")
	}
	if strings.HasPrefix(path, "/") {
		return "", fmt.Errorf("bao path %q must not start with /", path)
	}
	if strings.Contains(path, "..") {
		return "", fmt.Errorf("bao path %q must not contain ..", path)
	}
	if strings.Contains(path, "//") {
		return "", fmt.Errorf("bao path %q must not contain //", path)
	}
	for _, prefix := range reservedBaoPrefixes {
		if strings.HasPrefix(path, prefix) {
			return "", fmt.Errorf("bao path %q uses reserved prefix %q", path, prefix)
		}
	}
	return path, nil
}

// NamespaceAllowed reports whether ns may host SecretClaims. Denied wins over allowed;
// an empty AllowedNamespaces list means all (non-denied) namespaces are allowed.
func (c *Config) NamespaceAllowed(ns string) bool {
	for _, denied := range c.DeniedNamespaces {
		if denied == ns {
			return false
		}
	}
	if len(c.AllowedNamespaces) == 0 {
		return true
	}
	for _, allowed := range c.AllowedNamespaces {
		if allowed == ns {
			return true
		}
	}
	return false
}

// CopyAllowed reports whether claimNS may copy a secret from sourceNS.
func (p *Policy) CopyAllowed(claimNS, sourceNS string) bool {
	if claimNS == sourceNS {
		return true
	}
	for _, ns := range p.Copy[claimNS] {
		if ns == sourceNS {
			return true
		}
	}
	return false
}

// BaoPathAllowed reports whether claimNS may read path from Bao.
func (p *Policy) BaoPathAllowed(claimNS, path string) bool {
	normalized, err := NormalizeBaoPath(path)
	if err != nil {
		return false
	}

	if p.Bao.DefaultPathPrefix != "" {
		prefix := strings.ReplaceAll(p.Bao.DefaultPathPrefix, "{namespace}", claimNS)
		if prefix != "" && strings.HasPrefix(normalized, prefix) {
			return true
		}
	}

	for _, entry := range p.Bao.Paths[claimNS] {
		if strings.HasSuffix(entry, "/") {
			if strings.HasPrefix(normalized, entry) {
				return true
			}
		} else if entry == normalized {
			return true
		}
	}

	return false
}

// DcrProvider looks up a named DCR provider, only returning it if claimNS is
// in its AllowedNamespaces.
func (p *Policy) DcrProvider(claimNS, name string) (*DcrProvider, bool) {
	for i := range p.Dcr.Providers {
		if p.Dcr.Providers[i].Name != name {
			continue
		}
		provider := &p.Dcr.Providers[i]
		for _, ns := range provider.AllowedNamespaces {
			if ns == claimNS {
				return provider, true
			}
		}
		return nil, false
	}
	return nil, false
}

// ProviderBaoRole returns the Bao k8s-auth role mapped to podNS for the CSI provider.
func (c *Config) ProviderBaoRole(podNS string) (string, bool) {
	role, ok := c.Provider.BaoRoles[podNS]
	return role, ok
}
