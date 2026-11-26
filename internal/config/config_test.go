package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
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
	wantDenied := []string{"kube-system", "kube-public", "kube-node-lease", "secretfactory-system"}
	if len(cfg.DeniedNamespaces) != len(wantDenied) {
		t.Fatalf("DeniedNamespaces: got %v, want %v", cfg.DeniedNamespaces, wantDenied)
	}
	for i, ns := range wantDenied {
		if cfg.DeniedNamespaces[i] != ns {
			t.Errorf("DeniedNamespaces[%d]: got %q, want %q", i, cfg.DeniedNamespaces[i], ns)
		}
	}
	if cfg.RefreshInterval != time.Hour {
		t.Errorf("RefreshInterval: got %v, want 1h", cfg.RefreshInterval)
	}
	if cfg.ReconcileTimeout != 30*time.Second {
		t.Errorf("ReconcileTimeout: got %v, want 30s", cfg.ReconcileTimeout)
	}
	if cfg.MaxConcurrentReconciles != 2 {
		t.Errorf("MaxConcurrentReconciles: got %d, want 2", cfg.MaxConcurrentReconciles)
	}
	if cfg.Policy.Bao.DefaultPathPrefix != "kv/data/{namespace}/" {
		t.Errorf("Policy.Bao.DefaultPathPrefix: got %q, want %q", cfg.Policy.Bao.DefaultPathPrefix, "kv/data/{namespace}/")
	}
}

func writeConfig(t *testing.T, yamlStr string) string {
	t.Helper()
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")
	if err := os.WriteFile(configPath, []byte(yamlStr), 0600); err != nil {
		t.Fatalf("failed to write temp config file: %v", err)
	}
	return configPath
}

func TestLoadFromFile(t *testing.T) {
	configPath := writeConfig(t, `metricsBindAddress: ":9090"
healthProbeBindAddress: ":9091"
leaderElection: true
allowedNamespaces:
  - default
  - kube-system
deniedNamespaces:
  - forbidden-ns
refreshInterval: 2h
reconcileTimeout: 45s
maxConcurrentReconciles: 5
`)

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
	// deniedNamespaces present in file -> overrides default list entirely
	if len(cfg.DeniedNamespaces) != 1 || cfg.DeniedNamespaces[0] != "forbidden-ns" {
		t.Errorf("DeniedNamespaces: got %v, want [forbidden-ns]", cfg.DeniedNamespaces)
	}
	if cfg.RefreshInterval != 2*time.Hour {
		t.Errorf("RefreshInterval: got %v, want 2h", cfg.RefreshInterval)
	}
	if cfg.ReconcileTimeout != 45*time.Second {
		t.Errorf("ReconcileTimeout: got %v, want 45s", cfg.ReconcileTimeout)
	}
	if cfg.MaxConcurrentReconciles != 5 {
		t.Errorf("MaxConcurrentReconciles: got %d, want 5", cfg.MaxConcurrentReconciles)
	}
}

func TestLoadFileNotFound(t *testing.T) {
	_, err := Load("/nonexistent/config.yaml")
	if err == nil {
		t.Errorf("Load() with nonexistent file should error")
	}
}

func TestLoadPartialConfig(t *testing.T) {
	configPath := writeConfig(t, `leaderElection: true
allowedNamespaces:
  - restricted-ns
`)

	cfg, err := Load(configPath)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}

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
	// deniedNamespaces absent -> default list still applied
	if len(cfg.DeniedNamespaces) != 4 {
		t.Errorf("DeniedNamespaces should use default list: got %v", cfg.DeniedNamespaces)
	}
}

// A config containing only pre-hardening keys must still Load successfully
// with the new schema's defaults applied (backward compatibility for
// existing ConfigMaps).
func TestLoadLegacyConfigStillLoads(t *testing.T) {
	configPath := writeConfig(t, `metricsBindAddress: ":8080"
healthProbeBindAddress: ":8081"
leaderElection: false
allowedNamespaces: []
defaultCopyAllowedNamespaces:
  - default
bao:
  address: https://openbao.openbao.svc.cluster.local:8200
  role: secretfactory
  tokenPath: /var/run/secrets/bao/token
`)

	cfg, err := Load(configPath)
	if err != nil {
		t.Fatalf("Load() with legacy config should not error: %v", err)
	}
	if len(cfg.DeniedNamespaces) != 4 {
		t.Errorf("DeniedNamespaces default not applied: got %v", cfg.DeniedNamespaces)
	}
	if cfg.RefreshInterval != time.Hour {
		t.Errorf("RefreshInterval default not applied: got %v", cfg.RefreshInterval)
	}
}

func TestLoadExplicitEmptyDeniedNamespaces(t *testing.T) {
	configPath := writeConfig(t, "deniedNamespaces: []\n")
	cfg, err := Load(configPath)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}
	if len(cfg.DeniedNamespaces) != 0 {
		t.Errorf("explicit empty deniedNamespaces should not fall back to defaults: got %v", cfg.DeniedNamespaces)
	}
	if !cfg.NamespaceAllowed("kube-system") {
		t.Error(`NamespaceAllowed("kube-system") should be true when deniedNamespaces explicitly set to []`)
	}
}

// Mirrors the homelab rollout ConfigMap shape (B13): policy.bao.paths set,
// defaultPathPrefix key absent.
func TestLoadHomelabShapedBaoPolicy(t *testing.T) {
	configPath := writeConfig(t, `policy:
  copy:
    authentik: [platform]
  bao:
    paths:
      platform: [pki/cert/ca, pki_int/cert/ca]
`)
	cfg, err := Load(configPath)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}
	if cfg.Policy.Bao.DefaultPathPrefix != "kv/data/{namespace}/" {
		t.Errorf("DefaultPathPrefix should keep its default when absent: got %q", cfg.Policy.Bao.DefaultPathPrefix)
	}
	if !cfg.Policy.BaoPathAllowed("platform", "pki/cert/ca") {
		t.Error(`BaoPathAllowed("platform","pki/cert/ca") should be true`)
	}
	if !cfg.Policy.BaoPathAllowed("platform", "kv/data/platform/x") {
		t.Error(`BaoPathAllowed("platform","kv/data/platform/x") should be true via default prefix`)
	}
	if !cfg.Policy.CopyAllowed("authentik", "platform") {
		t.Error(`CopyAllowed("authentik","platform") should be true`)
	}
}

func TestLoadRejectsShortRefreshInterval(t *testing.T) {
	configPath := writeConfig(t, "refreshInterval: 30s\n")
	if _, err := Load(configPath); err == nil {
		t.Error("Load() should reject refreshInterval < 1m")
	}
}

func TestLoadRejectsDuplicateDcrProviderNames(t *testing.T) {
	configPath := writeConfig(t, `policy:
  dcr:
    providers:
      - name: authentik
        url: https://auth.example.com
        registrationPath: /application/o/register/
        tokenBaoPath: kv/data/authentik/dcr
        tokenBaoKey: token
        allowedNamespaces: [some-ns]
      - name: authentik
        url: https://auth2.example.com
        registrationPath: /application/o/register/
        tokenBaoPath: kv/data/authentik/dcr
        tokenBaoKey: token
        allowedNamespaces: [some-ns]
`)
	if _, err := Load(configPath); err == nil {
		t.Error("Load() should reject duplicate dcr provider names")
	}
}

func TestLoadRejectsHttpDcrURL(t *testing.T) {
	configPath := writeConfig(t, `policy:
  dcr:
    providers:
      - name: authentik
        url: http://auth.example.com
        registrationPath: /application/o/register/
        tokenBaoPath: kv/data/authentik/dcr
        tokenBaoKey: token
        allowedNamespaces: [some-ns]
`)
	if _, err := Load(configPath); err == nil {
		t.Error("Load() should reject a non-https dcr provider url")
	}
}

func TestLoadRejectsBadBaoPolicyPaths(t *testing.T) {
	for _, path := range []string{"../secret", "kv//data/x", "/kv/data/x"} {
		configPath := writeConfig(t, "policy:\n  bao:\n    paths:\n      tenant-a: [\""+path+"\"]\n")
		if _, err := Load(configPath); err == nil {
			t.Errorf("Load() should reject bao policy path %q", path)
		}
	}
}

func TestNamespaceAllowed(t *testing.T) {
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}

	if cfg.NamespaceAllowed("kube-system") {
		t.Error(`NamespaceAllowed("kube-system") should be false by default`)
	}
	if !cfg.NamespaceAllowed("default") {
		t.Error(`NamespaceAllowed("default") should be true by default`)
	}

	cfg.AllowedNamespaces = []string{"tenant-a"}
	if cfg.NamespaceAllowed("tenant-b") {
		t.Error(`NamespaceAllowed("tenant-b") should be false when not in allowlist`)
	}
	if !cfg.NamespaceAllowed("tenant-a") {
		t.Error(`NamespaceAllowed("tenant-a") should be true when in allowlist`)
	}

	// denied wins even if explicitly allowed
	cfg.DeniedNamespaces = []string{"tenant-a"}
	if cfg.NamespaceAllowed("tenant-a") {
		t.Error(`NamespaceAllowed("tenant-a") should be false when denied, even if allowed`)
	}
}

func TestCopyAllowed(t *testing.T) {
	p := &Policy{
		Copy: CopyPolicy{
			"authentik": []string{"platform"},
		},
	}

	if !p.CopyAllowed("authentik", "authentik") {
		t.Error("same-namespace copy should always be allowed")
	}
	if !p.CopyAllowed("authentik", "platform") {
		t.Error("authentik -> platform should be allowed by policy")
	}
	if p.CopyAllowed("tenant-a", "kube-system") {
		t.Error(`CopyAllowed("tenant-a","kube-system") should be false`)
	}
	if p.CopyAllowed("authentik", "gitlab") {
		t.Error("authentik -> gitlab should not be allowed (not in policy)")
	}
}

func TestBaoPathAllowed(t *testing.T) {
	p := &Policy{
		Bao: BaoPolicy{
			DefaultPathPrefix: "kv/data/{namespace}/",
			Paths: map[string][]string{
				"platform": {"pki/cert/ca", "pki_int/cert/ca"},
			},
		},
	}

	cases := []struct {
		ns, path string
		want     bool
	}{
		{"tenant-a", "auth/token/lookup-self", false},
		{"tenant-a", "kv/data/tenant-a/x", true},
		{"tenant-a", "kv/data/tenant-a/../other/x", false},
		{"tenant-a", "kv/data/tenant-b/x", false},
		{"platform", "pki/cert/ca", true},
		{"platform", "pki_int/cert/ca", true},
		{"platform", "pki_int/cert/other", false},
		{"tenant-a", "sys/mounts", false},
		{"tenant-a", "identity/entity/id/x", false},
		{"tenant-a", "cubbyhole/x", false},
		{"tenant-a", "kv//data/tenant-a/x", false},
		{"tenant-a", "/kv/data/tenant-a/x", false},
		{"tenant-a", "", false},
	}
	for _, c := range cases {
		got := p.BaoPathAllowed(c.ns, c.path)
		if got != c.want {
			t.Errorf("BaoPathAllowed(%q, %q) = %v, want %v", c.ns, c.path, got, c.want)
		}
	}
}

func TestBaoPathAllowedPrefixEntry(t *testing.T) {
	p := &Policy{
		Bao: BaoPolicy{
			Paths: map[string][]string{
				"tenant-a": {"kv/data/shared/"},
			},
		},
	}
	if !p.BaoPathAllowed("tenant-a", "kv/data/shared/x") {
		t.Error("prefix policy entry should allow matching path")
	}
	if p.BaoPathAllowed("tenant-a", "kv/data/shared") {
		t.Error("prefix entry should not match the bare prefix without trailing content boundary bypass")
	}
}

func TestBaoPathAllowedDefaultPrefixDisabled(t *testing.T) {
	p := &Policy{Bao: BaoPolicy{DefaultPathPrefix: ""}}
	if p.BaoPathAllowed("tenant-a", "kv/data/tenant-a/x") {
		t.Error("empty DefaultPathPrefix should disable the default rule")
	}
}

func TestDcrProvider(t *testing.T) {
	p := &Policy{
		Dcr: DcrPolicy{
			Providers: []DcrProvider{
				{Name: "authentik", URL: "https://auth.example.com", AllowedNamespaces: []string{"some-ns"}},
			},
		},
	}

	if _, ok := p.DcrProvider("some-ns", "unknown"); ok {
		t.Error("unknown provider should not be found")
	}
	if _, ok := p.DcrProvider("other-ns", "authentik"); ok {
		t.Error("provider should be denied for a namespace not in AllowedNamespaces")
	}
	provider, ok := p.DcrProvider("some-ns", "authentik")
	if !ok {
		t.Fatal("provider should be found for an allowed namespace")
	}
	if provider.Name != "authentik" {
		t.Errorf("provider.Name: got %q, want %q", provider.Name, "authentik")
	}
}

func TestProviderBaoRole(t *testing.T) {
	cfg := &Config{Provider: ProviderConfig{BaoRoles: map[string]string{"some-ns": "some-ns-role"}}}

	role, ok := cfg.ProviderBaoRole("some-ns")
	if !ok || role != "some-ns-role" {
		t.Errorf("ProviderBaoRole(some-ns) = (%q, %v), want (some-ns-role, true)", role, ok)
	}
	if _, ok := cfg.ProviderBaoRole("unmapped-ns"); ok {
		t.Error("ProviderBaoRole should fail for an unmapped namespace")
	}
}
