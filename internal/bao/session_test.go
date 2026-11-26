package bao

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

	"github.com/quxyzzy/secret-factory/internal/config"
)

// newTestServer starts a TLS httptest server faking the OpenBao HTTP API and
// returns it along with a CA cert file the vault client can trust.
func newTestServer(t *testing.T, loginCount, revokeCount *int32) (*httptest.Server, string) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/auth/kubernetes/login", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(loginCount, 1)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"auth": map[string]interface{}{"client_token": "test-token"},
		})
	})
	mux.HandleFunc("/v1/kv/data/myapp/db", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Vault-Token") != "test-token" {
			http.Error(w, "unauthorized", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"data": map[string]interface{}{
				"metadata": map[string]interface{}{"version": 1},
				"data":     map[string]interface{}{"password": "supersecret"},
			},
		})
	})
	// PKI CA read: {"data":{"certificate":"...","revocation_time":0,...}}, no "metadata" key.
	mux.HandleFunc("/v1/pki/cert/ca", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"data": map[string]interface{}{
				"certificate":     "-----BEGIN CERTIFICATE-----\nMIIB...\n-----END CERTIFICATE-----",
				"revocation_time": 0,
			},
		})
	})
	mux.HandleFunc("/v1/pki_int/cert/ca", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"data": map[string]interface{}{
				"certificate":     "-----BEGIN CERTIFICATE-----\nMIIC...\n-----END CERTIFICATE-----",
				"revocation_time": 0,
			},
		})
	})
	mux.HandleFunc("/v1/auth/token/revoke-self", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(revokeCount, 1)
		w.WriteHeader(http.StatusNoContent)
	})

	srv := httptest.NewTLSServer(mux)

	caPath := filepath.Join(t.TempDir(), "ca.crt")
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	require.NoError(t, os.WriteFile(caPath, caPEM, 0o600))

	return srv, caPath
}

func TestSession_ReadKVv2_UnwrapsData(t *testing.T) {
	var logins, revokes int32
	srv, caPath := newTestServer(t, &logins, &revokes)
	defer srv.Close()

	s := NewSessionWithJWT(config.BaoConfig{Address: srv.URL, CACertPath: caPath}, "testrole", "fake-jwt")

	data, err := s.Read(context.Background(), "kv/data/myapp/db")
	require.NoError(t, err)
	val, err := Field(data, "password")
	require.NoError(t, err)
	assert.Equal(t, "supersecret", val)
}

// TestSession_ReadPKICertCA is the live constraint check: homelab's
// platform/bao-client-ca claim reads pki/cert/ca and pki_int/cert/ca with key
// "certificate". These responses have no "metadata" key, so the KV v2
// unwrap rule must NOT trigger, and Field(data, "certificate") must return
// the raw PEM from the top-level "data" map.
func TestSession_ReadPKICertCA(t *testing.T) {
	var logins, revokes int32
	srv, caPath := newTestServer(t, &logins, &revokes)
	defer srv.Close()

	s := NewSessionWithJWT(config.BaoConfig{Address: srv.URL, CACertPath: caPath}, "testrole", "fake-jwt")

	data, err := s.Read(context.Background(), "pki/cert/ca")
	require.NoError(t, err)
	cert, err := Field(data, "certificate")
	require.NoError(t, err)
	assert.Contains(t, cert, "BEGIN CERTIFICATE")

	data, err = s.Read(context.Background(), "pki_int/cert/ca")
	require.NoError(t, err)
	cert, err = Field(data, "certificate")
	require.NoError(t, err)
	assert.Contains(t, cert, "BEGIN CERTIFICATE")
}

func TestSession_SingleLoginAcrossMultipleReads(t *testing.T) {
	var logins, revokes int32
	srv, caPath := newTestServer(t, &logins, &revokes)
	defer srv.Close()

	s := NewSessionWithJWT(config.BaoConfig{Address: srv.URL, CACertPath: caPath}, "testrole", "fake-jwt")

	_, err := s.Read(context.Background(), "kv/data/myapp/db")
	require.NoError(t, err)
	_, err = s.Read(context.Background(), "pki/cert/ca")
	require.NoError(t, err)
	_, err = s.Read(context.Background(), "pki_int/cert/ca")
	require.NoError(t, err)

	assert.Equal(t, int32(1), atomic.LoadInt32(&logins), "expected exactly one login across multiple Reads")
}

func TestSession_CloseRevokesToken(t *testing.T) {
	var logins, revokes int32
	srv, caPath := newTestServer(t, &logins, &revokes)
	defer srv.Close()

	s := NewSessionWithJWT(config.BaoConfig{Address: srv.URL, CACertPath: caPath}, "testrole", "fake-jwt")
	_, err := s.Read(context.Background(), "pki/cert/ca")
	require.NoError(t, err)

	s.Close(context.Background())
	assert.Equal(t, int32(1), atomic.LoadInt32(&revokes))
}

func TestSession_CloseWithoutLogin_NoOp(t *testing.T) {
	var logins, revokes int32
	srv, caPath := newTestServer(t, &logins, &revokes)
	defer srv.Close()

	s := NewSessionWithJWT(config.BaoConfig{Address: srv.URL, CACertPath: caPath}, "testrole", "fake-jwt")
	s.Close(context.Background())
	assert.Equal(t, int32(0), atomic.LoadInt32(&revokes))
}

func TestField_MissingKey(t *testing.T) {
	_, err := Field(map[string]interface{}{"a": "b"}, "missing")
	assert.ErrorContains(t, err, "key not found")
}

func TestField_NotAString(t *testing.T) {
	_, err := Field(map[string]interface{}{"a": 123}, "a")
	assert.ErrorContains(t, err, "not a string")
}
