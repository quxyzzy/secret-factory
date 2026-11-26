// Package bao provides a lazily-authenticating OpenBao session used by
// generators and the CSI provider to read Bao paths with a single login
// per reconcile / mount.
package bao

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	vaultapi "github.com/hashicorp/vault/api"
	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/quxyzzy/secret-factory/internal/config"
)

// Config is the OpenBao connection configuration used to establish a Session.
type Config = config.BaoConfig

// Session authenticates to OpenBao on first Read and caches the resulting
// client token for reuse by subsequent Reads. Safe for concurrent use,
// though keys are generated sequentially in practice.
type Session struct {
	mu     sync.Mutex
	client *vaultapi.Client

	address    string
	caCertPath string
	namespace  string

	role      string
	jwt       string
	tokenPath string

	loggedIn bool
}

// NewSession creates a Session using the operator identity: role from
// cfg.Role, JWT read from cfg.TokenPath at login time (so projected
// service account token rotation is respected).
func NewSession(cfg config.BaoConfig) *Session {
	return &Session{
		address:    cfg.Address,
		caCertPath: cfg.CACertPath,
		namespace:  cfg.Namespace,
		role:       cfg.Role,
		tokenPath:  cfg.TokenPath,
	}
}

// NewSessionWithJWT creates a Session using an explicit pod-identity JWT and
// role, as used by the CSI provider's live-from-Bao mode.
func NewSessionWithJWT(cfg config.BaoConfig, role, jwt string) *Session {
	return &Session{
		address:    cfg.Address,
		caCertPath: cfg.CACertPath,
		namespace:  cfg.Namespace,
		role:       role,
		jwt:        jwt,
	}
}

func (s *Session) ensureClient() error {
	if s.client != nil {
		return nil
	}

	vcfg := vaultapi.DefaultConfig()
	vcfg.Address = s.address
	vcfg.MaxRetries = 1
	vcfg.Timeout = 10 * time.Second

	tlsCfg := &vaultapi.TLSConfig{}
	if s.caCertPath != "" {
		tlsCfg.CACert = s.caCertPath
	}
	if err := vcfg.ConfigureTLS(tlsCfg); err != nil {
		return fmt.Errorf("bao: configure TLS: %w", err)
	}

	client, err := vaultapi.NewClient(vcfg)
	if err != nil {
		return fmt.Errorf("bao: new client: %w", err)
	}
	if s.namespace != "" {
		client.SetNamespace(s.namespace)
	}

	s.client = client
	return nil
}

func (s *Session) login(ctx context.Context) error {
	jwt := s.jwt
	if jwt == "" {
		if s.tokenPath == "" {
			return fmt.Errorf("bao: no JWT or token path configured")
		}
		data, err := os.ReadFile(s.tokenPath)
		if err != nil {
			return fmt.Errorf("bao: read SA token from %s: %w", s.tokenPath, err)
		}
		jwt = string(data)
	}
	if s.role == "" {
		return fmt.Errorf("bao: no role configured")
	}

	loginData := map[string]interface{}{
		"jwt":  jwt,
		"role": s.role,
	}
	secret, err := s.client.Logical().WriteWithContext(ctx, "auth/kubernetes/login", loginData)
	if err != nil {
		return fmt.Errorf("bao: kubernetes auth login: %w", err)
	}
	if secret == nil || secret.Auth == nil {
		return fmt.Errorf("bao: kubernetes auth returned nil token")
	}

	s.client.SetToken(secret.Auth.ClientToken)
	s.loggedIn = true
	return nil
}

// Read logs in on first call (once per Session) and reads path, returning
// the response data. KV v2 responses (path contains "/data/" and the
// response carries both "metadata" and a nested "data" map) are unwrapped
// to the inner data.data map; every other response (including PKI reads
// like pki/cert/ca, and KV v1) is returned as-is.
func (s *Session) Read(ctx context.Context, path string) (map[string]interface{}, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureClient(); err != nil {
		return nil, err
	}
	if !s.loggedIn {
		if err := s.login(ctx); err != nil {
			return nil, err
		}
	}

	secret, err := s.client.Logical().ReadWithContext(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("bao: read %s: %w", path, err)
	}
	if secret == nil {
		return nil, fmt.Errorf("bao: path %s not found", path)
	}

	return unwrapKVv2(path, secret.Data), nil
}

// unwrapKVv2 unwraps a KV v2 envelope (data.data) only when the path looks
// like a KV v2 data path and the response actually carries the v2 envelope
// (a "metadata" key alongside a nested "data" map). This avoids misreading
// a KV v1 or PKI response that merely happens to have a field named "data"
// (e.g. pki/cert/ca returns {"data":{"certificate":"...", ...}} with no
// "metadata" key, and must NOT be unwrapped).
func unwrapKVv2(path string, data map[string]interface{}) map[string]interface{} {
	if !strings.Contains(path, "/data/") {
		return data
	}
	if _, hasMetadata := data["metadata"]; !hasMetadata {
		return data
	}
	nested, ok := data["data"].(map[string]interface{})
	if !ok {
		return data
	}
	return nested
}

// Close revokes the session's token if one was obtained. Errors are logged,
// not returned, since callers typically defer Close.
func (s *Session) Close(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.loggedIn || s.client == nil {
		return
	}
	if err := s.client.Auth().Token().RevokeSelfWithContext(ctx, ""); err != nil {
		ctrl.LoggerFrom(ctx).Error(err, "bao: revoke-self failed")
	}
	s.loggedIn = false
}

// Field extracts a string value for key from a Read result.
func Field(data map[string]interface{}, key string) (string, error) {
	val, ok := data[key]
	if !ok {
		return "", fmt.Errorf("key not found: %q", key)
	}
	str, ok := val.(string)
	if !ok {
		return "", fmt.Errorf("key %q: not a string", key)
	}
	return str, nil
}
