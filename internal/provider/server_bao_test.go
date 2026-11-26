package provider

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	pb "sigs.k8s.io/secrets-store-csi-driver/provider/v1alpha1"

	"github.com/quxyzzy/secret-factory/internal/config"
)

func mountReq(attrsJSON string) *pb.MountRequest {
	return &pb.MountRequest{Attributes: attrsJSON}
}

// newBaoTestServer fakes the OpenBao HTTP API for live-from-Bao provider
// tests: login + one KV v2 read at kv/data/myapp/db. It asserts the login
// request uses the mapped role and the camelCase-extracted JWT, never the
// controller's role.
func newBaoTestServer(t *testing.T, loginCount *int32) (*httptest.Server, string) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/auth/kubernetes/login", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Role string `json:"role"`
			JWT  string `json:"jwt"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		assert.Equal(t, "myapp-role", body.Role, "provider must use the pod-namespace-mapped role, not the controller role")
		assert.Equal(t, "camelcase-jwt", body.JWT)
		atomic.AddInt32(loginCount, 1)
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

func baoTestAttrs(t *testing.T, srv *httptest.Server, ns string, extra map[string]string) string {
	t.Helper()
	attrs := map[string]string{
		"baoPath":                                  "kv/data/myapp/db",
		"baoKey":                                   "password",
		"csi.storage.k8s.io/pod.namespace":         ns,
		"csi.storage.k8s.io/serviceAccount.name":   "myapp",
		"csi.storage.k8s.io/serviceAccount.tokens": `{"vault":{"token":"camelcase-jwt"}}`,
	}
	for k, v := range extra {
		attrs[k] = v
	}
	b, err := json.Marshal(attrs)
	require.NoError(t, err)
	return string(b)
}

func testProviderConfig(url string) *config.Config {
	return &config.Config{
		Bao: config.BaoConfig{Address: url},
		Policy: config.Policy{
			Bao: config.BaoPolicy{DefaultPathPrefix: "kv/data/{namespace}/"},
		},
		Provider: config.ProviderConfig{
			BaoRoles: map[string]string{"myapp": "myapp-role"},
		},
	}
}

func TestMountBao_CamelCaseTokenAndMappedRole(t *testing.T) {
	var logins int32
	srv, caPath := newBaoTestServer(t, &logins)
	defer srv.Close()

	cfg := testProviderConfig(srv.URL)
	cfg.Bao.CACertPath = caPath

	p := &SecretFactoryProvider{Config: cfg}
	resp, err := p.Mount(context.Background(), mountReq(baoTestAttrs(t, srv, "myapp", nil)))
	require.NoError(t, err)
	require.Nil(t, resp.Error)
	require.Len(t, resp.Files, 1)
	assert.Equal(t, "supersecret", string(resp.Files[0].Contents))
	assert.Equal(t, "password", resp.Files[0].Path)
	assert.EqualValues(t, 1, atomic.LoadInt32(&logins))
}

func TestMountBao_LowercaseTokenKeyIgnored(t *testing.T) {
	var logins int32
	srv, caPath := newBaoTestServer(t, &logins)
	defer srv.Close()

	cfg := testProviderConfig(srv.URL)
	cfg.Bao.CACertPath = caPath

	attrs := map[string]string{
		"baoPath":                                  "kv/data/myapp/db",
		"baoKey":                                   "password",
		"csi.storage.k8s.io/pod.namespace":         "myapp",
		"csi.storage.k8s.io/serviceAccount.name":   "myapp",
		"csi.storage.k8s.io/serviceaccount.tokens": `{"vault":{"token":"lowercase-jwt"}}`, // wrong case, must be ignored
	}
	b, err := json.Marshal(attrs)
	require.NoError(t, err)

	p := &SecretFactoryProvider{Config: cfg}
	_, err = p.Mount(context.Background(), mountReq(string(b)))
	require.Error(t, err)
	assert.EqualValues(t, 0, atomic.LoadInt32(&logins))
}

func TestMountBao_UnmappedNamespaceRefused(t *testing.T) {
	var logins int32
	srv, caPath := newBaoTestServer(t, &logins)
	defer srv.Close()

	cfg := testProviderConfig(srv.URL)
	cfg.Bao.CACertPath = caPath

	p := &SecretFactoryProvider{Config: cfg}
	_, err := p.Mount(context.Background(), mountReq(baoTestAttrs(t, srv, "other-ns", nil)))
	require.Error(t, err)
	assert.EqualValues(t, 0, atomic.LoadInt32(&logins))
}

func TestMountBao_DisallowedPathRefused(t *testing.T) {
	var logins int32
	srv, caPath := newBaoTestServer(t, &logins)
	defer srv.Close()

	cfg := testProviderConfig(srv.URL)
	cfg.Bao.CACertPath = caPath
	cfg.Policy.Bao.DefaultPathPrefix = "" // disable default prefix so myapp/db is denied

	p := &SecretFactoryProvider{Config: cfg}
	_, err := p.Mount(context.Background(), mountReq(baoTestAttrs(t, srv, "myapp", nil)))
	require.Error(t, err)
	assert.EqualValues(t, 0, atomic.LoadInt32(&logins))
}

func TestMountBao_OutputFileTraversalRefused(t *testing.T) {
	var logins int32
	srv, caPath := newBaoTestServer(t, &logins)
	defer srv.Close()

	cfg := testProviderConfig(srv.URL)
	cfg.Bao.CACertPath = caPath

	p := &SecretFactoryProvider{Config: cfg}
	_, err := p.Mount(context.Background(), mountReq(baoTestAttrs(t, srv, "myapp", map[string]string{"outputFile": "../../etc/passwd"})))
	require.Error(t, err)
	assert.EqualValues(t, 0, atomic.LoadInt32(&logins))
}

func TestMountBao_OutputFileAbsoluteRefused(t *testing.T) {
	var logins int32
	srv, caPath := newBaoTestServer(t, &logins)
	defer srv.Close()

	cfg := testProviderConfig(srv.URL)
	cfg.Bao.CACertPath = caPath

	p := &SecretFactoryProvider{Config: cfg}
	_, err := p.Mount(context.Background(), mountReq(baoTestAttrs(t, srv, "myapp", map[string]string{"outputFile": "/etc/passwd"})))
	require.Error(t, err)
	assert.EqualValues(t, 0, atomic.LoadInt32(&logins))
}

func TestMountBao_NoConfigRefused(t *testing.T) {
	p := &SecretFactoryProvider{}
	_, err := p.Mount(context.Background(), mountReq(`{"baoPath":"kv/data/myapp/db","baoKey":"password","csi.storage.k8s.io/pod.namespace":"myapp"}`))
	require.Error(t, err)
}
