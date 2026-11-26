package generator

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	v1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
	"github.com/quxyzzy/secret-factory/internal/bao"
	"github.com/quxyzzy/secret-factory/internal/config"
)

func newTestBaoServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/auth/kubernetes/login", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"auth": map[string]interface{}{"client_token": "test-token"},
		})
	})
	mux.HandleFunc("/v1/kv/data/myapp/db", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"data": map[string]interface{}{
				"metadata": map[string]interface{}{"version": 1},
				"data":     map[string]interface{}{"password": "supersecret"},
			},
		})
	})

	srv := httptest.NewTLSServer(mux)
	caPath := filepath.Join(t.TempDir(), "ca.crt")
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	require.NoError(t, os.WriteFile(caPath, caPEM, 0o600))
	return srv, caPath
}

func TestGenerateBao_Success(t *testing.T) {
	srv, caPath := newTestBaoServer(t)
	defer srv.Close()

	cfg := config.BaoConfig{Address: srv.URL, CACertPath: caPath}
	s := bao.NewSessionWithJWT(cfg, "testrole", "fake-jwt")
	// allow exact path for this namespace
	policy := &config.Policy{Bao: config.BaoPolicy{Paths: map[string][]string{"myapp": {"kv/data/myapp/db"}}}}

	spec := &v1alpha1.BaoGenerator{Path: "kv/data/myapp/db", Key: "password"}
	got, err := GenerateBao(context.Background(), s, policy, "myapp", spec)
	require.NoError(t, err)
	assert.Equal(t, "supersecret", got)
}

func TestGenerateBao_PolicyDenied_ReservedPrefix(t *testing.T) {
	srv, caPath := newTestBaoServer(t)
	defer srv.Close()

	cfg := config.BaoConfig{Address: srv.URL, CACertPath: caPath}
	s := bao.NewSessionWithJWT(cfg, "testrole", "fake-jwt")
	policy := &config.Policy{}

	spec := &v1alpha1.BaoGenerator{Path: "auth/token/lookup-self", Key: "id"}
	_, err := GenerateBao(context.Background(), s, policy, "myapp", spec)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrPolicyDenied)
}

func TestGenerateBao_PolicyDenied_OtherNamespace(t *testing.T) {
	srv, caPath := newTestBaoServer(t)
	defer srv.Close()

	cfg := config.BaoConfig{Address: srv.URL, CACertPath: caPath}
	s := bao.NewSessionWithJWT(cfg, "testrole", "fake-jwt")
	policy := &config.Policy{}
	policy.Bao.Paths = map[string][]string{"myapp": {"kv/data/myapp/db"}}

	spec := &v1alpha1.BaoGenerator{Path: "kv/data/other-ns/x", Key: "password"}
	_, err := GenerateBao(context.Background(), s, policy, "myapp", spec)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrPolicyDenied)
}

func TestGenerateBao_MissingKey(t *testing.T) {
	srv, caPath := newTestBaoServer(t)
	defer srv.Close()

	cfg := config.BaoConfig{Address: srv.URL, CACertPath: caPath}
	s := bao.NewSessionWithJWT(cfg, "testrole", "fake-jwt")
	policy := &config.Policy{}
	policy.Bao.Paths = map[string][]string{"myapp": {"kv/data/myapp/db"}}

	spec := &v1alpha1.BaoGenerator{Path: "kv/data/myapp/db", Key: "missing"}
	_, err := GenerateBao(context.Background(), s, policy, "myapp", spec)
	require.Error(t, err)
}
