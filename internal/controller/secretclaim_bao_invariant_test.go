package controller

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
	"github.com/quxyzzy/secret-factory/internal/config"
)

// newTestBaoServer starts a fake OpenBao (login + two PKI CA reads) and
// returns its config wiring (address, CA cert path, token file path).
func newTestBaoServer(t *testing.T) config.BaoConfig {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/auth/kubernetes/login", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"auth": map[string]interface{}{"client_token": "test-token"},
		})
	})
	mux.HandleFunc("/v1/pki_int/cert/ca", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"data": map[string]interface{}{"certificate": "PKI-INT-CA"},
		})
	})
	mux.HandleFunc("/v1/pki/cert/ca", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"data": map[string]interface{}{"certificate": "ROOT-CA"},
		})
	})

	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	caPath := filepath.Join(dir, "ca.crt")
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	require.NoError(t, os.WriteFile(caPath, caPEM, 0o600))

	tokenPath := filepath.Join(dir, "token")
	require.NoError(t, os.WriteFile(tokenPath, []byte("fake-jwt"), 0o600))

	return config.BaoConfig{
		Address:    srv.URL,
		Role:       "secretfactory",
		TokenPath:  tokenPath,
		CACertPath: caPath,
	}
}

// TestReconcile_BaoClientCA_IdenticalBytesNoWrite reproduces the platform/bao-client-ca
// shape (copy + bao + template) from the live invariants: when the underlying
// sources are unchanged, two reconciles must produce byte-identical secret data
// and the second one must not write (resourceVersion unchanged).
func TestReconcile_BaoClientCA_IdenticalBytesNoWrite(t *testing.T) {
	ctx := context.Background()
	scheme := newCtrlTestScheme(t)

	cnpgSource := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "cnpg-ca", Namespace: "platform"},
		Data:       map[string][]byte{"tls.crt": []byte("CNPG-CA")},
	}

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "bao-client-ca", Namespace: "platform"},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "bao-client-ca",
			SecretType: corev1.SecretTypeOpaque,
			Policy:     secretfactoryv1alpha1.PolicySpec{CreateMode: "Always"},
			Keys: []secretfactoryv1alpha1.KeySpec{
				{Name: "cnpg_ca_crt", Generator: &secretfactoryv1alpha1.GeneratorConfig{
					Copy: &secretfactoryv1alpha1.CopyGenerator{Namespace: "platform", Name: "cnpg-ca", Key: "tls.crt"},
				}},
				{Name: "pki_int_ca", Generator: &secretfactoryv1alpha1.GeneratorConfig{
					Bao: &secretfactoryv1alpha1.BaoGenerator{Path: "pki_int/cert/ca", Key: "certificate"},
				}},
				{Name: "root_ca", Generator: &secretfactoryv1alpha1.GeneratorConfig{
					Bao: &secretfactoryv1alpha1.BaoGenerator{Path: "pki/cert/ca", Key: "certificate"},
				}},
				{Name: "ca.crt", Generator: &secretfactoryv1alpha1.GeneratorConfig{
					Template: &secretfactoryv1alpha1.TemplateGenerator{
						Template: "{{.cnpg_ca_crt}}\n{{.pki_int_ca}}\n{{.root_ca}}\n",
					},
				}},
			},
		},
	}

	existingSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "bao-client-ca",
			Namespace: "platform",
			Labels: map[string]string{
				"secretfactory.io/managed":         "true",
				"secretfactory.io/claim-name":      "bao-client-ca",
				"secretfactory.io/claim-namespace": "platform",
			},
			Annotations: map[string]string{"secretfactory.io/controller-version": "v1alpha1"},
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{
			"cnpg_ca_crt": []byte("CNPG-CA"),
			"pki_int_ca":  []byte("PKI-INT-CA"),
			"root_ca":     []byte("ROOT-CA"),
			"ca.crt":      []byte("CNPG-CA\nPKI-INT-CA\nROOT-CA\n"),
		},
	}
	require.NoError(t, controllerutil.SetControllerReference(claim, existingSecret, scheme))

	cl := fake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(&secretfactoryv1alpha1.SecretClaim{}).
		WithObjects(claim, existingSecret, cnpgSource).
		Build()

	r := &SecretClaimReconciler{
		Client:   cl,
		Scheme:   scheme,
		Recorder: &record.FakeRecorder{Events: make(chan string, 100)},
		Config: &config.Config{
			Bao:             newTestBaoServer(t),
			RefreshInterval: 20 * time.Minute,
			Policy: config.Policy{
				Bao: config.BaoPolicy{
					Paths: map[string][]string{
						"platform": {"pki/cert/ca", "pki_int/cert/ca"},
					},
				},
			},
		},
	}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}

	originalRV := existingSecret.ResourceVersion

	result, err := r.Reconcile(ctx, req)
	require.NoError(t, err)
	require.Equal(t, r.Config.RefreshInterval, result.RequeueAfter)

	fetched := &corev1.Secret{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Name: "bao-client-ca", Namespace: "platform"}, fetched))
	require.Equal(t, originalRV, fetched.ResourceVersion, "identical bytes must not trigger a write")
	require.Equal(t, "CNPG-CA\nPKI-INT-CA\nROOT-CA\n", string(fetched.Data["ca.crt"]))

	// Second reconcile: still identical, still no write.
	result, err = r.Reconcile(ctx, req)
	require.NoError(t, err)
	require.Equal(t, r.Config.RefreshInterval, result.RequeueAfter)
	refetched := &corev1.Secret{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Name: "bao-client-ca", Namespace: "platform"}, refetched))
	require.Equal(t, originalRV, refetched.ResourceVersion)
}
