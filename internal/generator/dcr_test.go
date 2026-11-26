package generator

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	v1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
	"github.com/quxyzzy/secret-factory/internal/bao"
	"github.com/quxyzzy/secret-factory/internal/config"
)

func newDcrHTTPClient() *http.Client {
	return &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func newDcrTestBao(t *testing.T, tokenPath, tokenKey, tokenValue string) *bao.Session {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/auth/kubernetes/login", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"auth": map[string]interface{}{"client_token": "test-token"},
		})
	})
	mux.HandleFunc("/v1/"+tokenPath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"data": map[string]interface{}{tokenKey: tokenValue},
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	cfg := config.BaoConfig{Address: srv.URL}
	return bao.NewSessionWithJWT(cfg, "testrole", "fake-jwt")
}

func TestGenerateDcrClient_Success(t *testing.T) {
	var gotAuth string
	regSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]string{"client_id": "abc", "client_secret": "xyz"})
	}))
	defer regSrv.Close()

	s := newDcrTestBao(t, "kv/data/authentik/dcr", "token", "op-token")
	policy := &config.Policy{Dcr: config.DcrPolicy{Providers: []config.DcrProvider{{
		Name:              "authentik",
		URL:               regSrv.URL,
		RegistrationPath:  "/register",
		TokenBaoPath:      "kv/data/authentik/dcr",
		TokenBaoKey:       "token",
		AllowedNamespaces: []string{"myapp"},
	}}}}

	deps := Deps{Bao: s, Policy: policy, Namespace: "myapp", HTTP: newDcrHTTPClient()}
	spec := &v1alpha1.DcrClientGenerator{Provider: "authentik", ClientName: "Test Client"}

	got, err := GenerateDcrClient(context.Background(), deps, spec)
	require.NoError(t, err)
	assert.Equal(t, "Bearer op-token", gotAuth)

	var parsed dcrResponse
	require.NoError(t, json.Unmarshal([]byte(got), &parsed))
	assert.Equal(t, "abc", parsed.ClientID)
	assert.Equal(t, "xyz", parsed.ClientSecret)
}

func TestGenerateDcrClient_UnknownProviderDenied(t *testing.T) {
	deps := Deps{Policy: &config.Policy{}, Namespace: "myapp", HTTP: newDcrHTTPClient()}
	spec := &v1alpha1.DcrClientGenerator{Provider: "does-not-exist", ClientName: "Test"}

	_, err := GenerateDcrClient(context.Background(), deps, spec)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrPolicyDenied)
}

func TestGenerateDcrClient_NamespaceNotAllowedDenied(t *testing.T) {
	policy := &config.Policy{Dcr: config.DcrPolicy{Providers: []config.DcrProvider{{
		Name:              "authentik",
		URL:               "https://auth.example.com",
		RegistrationPath:  "/register",
		AllowedNamespaces: []string{"other-ns"},
	}}}}
	deps := Deps{Policy: policy, Namespace: "myapp", HTTP: newDcrHTTPClient()}
	spec := &v1alpha1.DcrClientGenerator{Provider: "authentik", ClientName: "Test"}

	_, err := GenerateDcrClient(context.Background(), deps, spec)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrPolicyDenied)
}

func TestGenerateDcrClient_RedirectNotFollowed(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("redirect target must not be reached")
	}))
	defer target.Close()

	regSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer regSrv.Close()

	s := newDcrTestBao(t, "kv/data/authentik/dcr", "token", "op-token")
	policy := &config.Policy{Dcr: config.DcrPolicy{Providers: []config.DcrProvider{{
		Name:              "authentik",
		URL:               regSrv.URL,
		RegistrationPath:  "/register",
		TokenBaoPath:      "kv/data/authentik/dcr",
		TokenBaoKey:       "token",
		AllowedNamespaces: []string{"myapp"},
	}}}}
	deps := Deps{Bao: s, Policy: policy, Namespace: "myapp", HTTP: newDcrHTTPClient()}
	spec := &v1alpha1.DcrClientGenerator{Provider: "authentik", ClientName: "Test"}

	_, err := GenerateDcrClient(context.Background(), deps, spec)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "status 302")
}

func TestGenerateDcrClient_ErrorBodyNotLeaked(t *testing.T) {
	const secretDetail = "internal-stack-trace-do-not-leak"
	regSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(secretDetail))
	}))
	defer regSrv.Close()

	s := newDcrTestBao(t, "kv/data/authentik/dcr", "token", "op-token")
	policy := &config.Policy{Dcr: config.DcrPolicy{Providers: []config.DcrProvider{{
		Name:              "authentik",
		URL:               regSrv.URL,
		RegistrationPath:  "/register",
		TokenBaoPath:      "kv/data/authentik/dcr",
		TokenBaoKey:       "token",
		AllowedNamespaces: []string{"myapp"},
	}}}}
	deps := Deps{Bao: s, Policy: policy, Namespace: "myapp", HTTP: newDcrHTTPClient()}
	spec := &v1alpha1.DcrClientGenerator{Provider: "authentik", ClientName: "Test"}

	_, err := GenerateDcrClient(context.Background(), deps, spec)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), secretDetail)
	assert.Contains(t, err.Error(), "status 400")
}
