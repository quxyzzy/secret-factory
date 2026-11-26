package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
	"github.com/quxyzzy/secret-factory/internal/config"
)

// B12.2: re-run the reviews' concrete attacks end-to-end through Reconcile
// (not just the generator-level unit tests already in internal/generator),
// to prove the wiring in secretclaim_controller.go itself denies them. Each
// test cites the review finding ID it reproduces.

// S-C1 (security review): a claim widens its own allowCopyFrom to a namespace
// the operator config never granted. Must be denied even though the attacker
// fully controls the claim spec, exactly as in the review's attack YAML.
func TestSecurityRegression_C1_CopyWidensAllowCopyFrom_DeniedEndToEnd(t *testing.T) {
	ctx := context.Background()

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "loot", Namespace: "tenant-a"},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "loot",
			SecretType: corev1.SecretTypeOpaque,
			Immutable:  ptr.To(false),
			Policy: secretfactoryv1alpha1.PolicySpec{
				CreateMode:    "IfNotExists",
				AllowCopyFrom: []string{"kube-system", "openbao", "cnpg-system"},
			},
			Keys: []secretfactoryv1alpha1.KeySpec{
				{
					Name: "x",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Copy: &secretfactoryv1alpha1.CopyGenerator{
							Namespace: "kube-system",
							Name:      "any-secret",
							Key:       "token",
						},
					},
				},
			},
		},
	}

	// No config.Policy.Copy entry for tenant-a at all: operator never granted this.
	r, cl := newTestReconciler(t, claim)
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}

	result, err := r.Reconcile(ctx, req)
	require.Error(t, err)
	require.True(t, isTerminal(err))
	require.Equal(t, ctrl.Result{}, result)

	updated := &secretfactoryv1alpha1.SecretClaim{}
	require.NoError(t, cl.Get(ctx, req.NamespacedName, updated))
	cond := readyCondition(updated)
	require.NotNil(t, cond)
	require.Equal(t, "PolicyDenied", cond.Reason)

	// The attacker must not end up with a secret containing kube-system data.
	require.Error(t, cl.Get(ctx, types.NamespacedName{Name: "loot", Namespace: "tenant-a"}, &corev1.Secret{}))
}

// S-C2: a claim points a bao generator at auth/token/lookup-self to steal the
// operator's own live Bao client token via Field("id"). Must be denied by
// policy before any Bao network call is made (the fake Bao server here has no
// login/lookup-self handlers at all, so a passing test proves the read never
// happened).
func TestSecurityRegression_C2_BaoLookupSelf_DeniedEndToEnd(t *testing.T) {
	ctx := context.Background()

	// Server with NO handlers registered: any request (login, lookup-self)
	// would 404. If the code under test reached Bao at all, this test would
	// fail with a Bao read error instead of the expected PolicyDenied.
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "steal-token", Namespace: "tenant-a"},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "steal-token",
			SecretType: corev1.SecretTypeOpaque,
			Immutable:  ptr.To(false),
			Policy:     secretfactoryv1alpha1.PolicySpec{CreateMode: "IfNotExists"},
			Keys: []secretfactoryv1alpha1.KeySpec{
				{
					Name: "x",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Bao: &secretfactoryv1alpha1.BaoGenerator{
							Path: "auth/token/lookup-self",
							Key:  "id",
						},
					},
				},
			},
		},
	}

	r, cl := newTestReconciler(t, claim)
	r.Config.Bao = config.BaoConfig{Address: srv.URL, Role: "secretfactory", TokenPath: "/nonexistent"}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}

	result, err := r.Reconcile(ctx, req)
	require.Error(t, err)
	require.True(t, isTerminal(err))
	require.Equal(t, ctrl.Result{}, result)

	updated := &secretfactoryv1alpha1.SecretClaim{}
	require.NoError(t, cl.Get(ctx, req.NamespacedName, updated))
	cond := readyCondition(updated)
	require.NotNil(t, cond)
	require.Equal(t, "PolicyDenied", cond.Reason)
	require.Error(t, cl.Get(ctx, types.NamespacedName{Name: "steal-token", Namespace: "tenant-a"}, &corev1.Secret{}))
}

// S-C3 (structural fix, D5): the review's attack set an attacker-chosen
// providerURL/registrationPath/dcrTokenBaoPath to exfiltrate a Bao secret and
// SSRF the operator. Those fields no longer exist on the API - dcrClient now
// only references a provider *by name* from server-side config (D5). This
// test proves an unauthorized provider name is denied before any HTTP call,
// using a registration server that would fail the test if hit.
func TestSecurityRegression_C3_DcrUnknownProvider_DeniedEndToEnd(t *testing.T) {
	ctx := context.Background()

	hit := false
	regSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = true
		w.WriteHeader(http.StatusOK)
	}))
	defer regSrv.Close()

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "dcr-attack", Namespace: "tenant-a"},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "dcr-attack",
			SecretType: corev1.SecretTypeOpaque,
			Immutable:  ptr.To(false),
			Policy:     secretfactoryv1alpha1.PolicySpec{CreateMode: "IfNotExists"},
			Keys: []secretfactoryv1alpha1.KeySpec{
				{
					Name: "x",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						DcrClient: &secretfactoryv1alpha1.DcrClientGenerator{
							Provider:   "attacker-controlled", // not in config.Policy.Dcr.Providers
							ClientName: "attack",
						},
					},
				},
			},
		},
	}

	r, cl := newTestReconciler(t, claim)
	r.Config.Policy.Dcr = config.DcrPolicy{Providers: []config.DcrProvider{
		{Name: "authentik", URL: regSrv.URL, RegistrationPath: "/register", AllowedNamespaces: []string{"tenant-a"}},
	}}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}

	result, err := r.Reconcile(ctx, req)
	require.Error(t, err)
	require.True(t, isTerminal(err))
	require.Equal(t, ctrl.Result{}, result)
	require.False(t, hit, "registration endpoint must never be contacted for a denied provider")

	updated := &secretfactoryv1alpha1.SecretClaim{}
	require.NoError(t, cl.Get(ctx, req.NamespacedName, updated))
	require.Equal(t, "PolicyDenied", readyCondition(updated).Reason)
}

// S-H5 loop 2: rotation.maxAge below the 1h floor (or negative) must be
// rejected as a terminal error at Reconcile time, not silently accepted and
// re-evaluated as "due" on every watch event.
func TestSecurityRegression_H5_TinyMaxAge_RejectedEndToEnd(t *testing.T) {
	ctx := context.Background()

	claim := basicRandomClaim("tiny-maxage", "tenant-a", "tiny-maxage", "Always")
	claim.Spec.Rotation = &secretfactoryv1alpha1.RotationSpec{MaxAge: "1ms"}

	r, cl := newTestReconciler(t, claim)
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}

	result, err := r.Reconcile(ctx, req)
	require.Error(t, err)
	require.True(t, isTerminal(err))
	require.Equal(t, ctrl.Result{}, result)

	updated := &secretfactoryv1alpha1.SecretClaim{}
	require.NoError(t, cl.Get(ctx, req.NamespacedName, updated))
	require.Equal(t, "RotationInvalid", readyCondition(updated).Reason)

	// No secret should have been created off the back of a claim that never
	// validated.
	require.Error(t, cl.Get(ctx, types.NamespacedName{Name: "tiny-maxage", Namespace: "tenant-a"}, &corev1.Secret{}))
}

// A-H2 / S-H5 loop 1: a dcrClient key in Always mode must reuse its existing
// value across reconciles instead of registering a new OIDC client (and
// rewriting the Secret, which would re-trigger Owns() and loop) every pass.
// This drives two full Reconcile calls and asserts the registration endpoint
// is hit at most once.
func TestSecurityRegression_H5_DcrClientAlways_ReusedAcrossReconciles(t *testing.T) {
	ctx := context.Background()

	registrations := 0
	regSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		registrations++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"client_id":     "client-1",
			"client_secret": "secret-1",
		})
	}))
	defer regSrv.Close()

	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/auth/kubernetes/login":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"auth": map[string]interface{}{"client_token": "test-token"},
			})
		case "/v1/kv/data/authentik/dcr":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"data": map[string]interface{}{"token": "dcr-token"},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer tokenSrv.Close()

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "dcr-loop", Namespace: "tenant-a"},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "dcr-loop",
			SecretType: corev1.SecretTypeOpaque,
			Immutable:  ptr.To(false),
			Policy:     secretfactoryv1alpha1.PolicySpec{CreateMode: "Always"},
			Keys: []secretfactoryv1alpha1.KeySpec{
				{
					Name: "client",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						DcrClient: &secretfactoryv1alpha1.DcrClientGenerator{
							Provider:   "authentik",
							ClientName: "test",
						},
					},
				},
			},
		},
	}

	tokenPath := filepath.Join(t.TempDir(), "token")
	require.NoError(t, os.WriteFile(tokenPath, []byte("fake-jwt"), 0o600))

	r, cl := newTestReconciler(t, claim)
	r.Config.Bao = config.BaoConfig{Address: tokenSrv.URL, Role: "secretfactory", TokenPath: tokenPath}
	r.Config.Policy.Dcr = config.DcrPolicy{Providers: []config.DcrProvider{
		{
			Name:              "authentik",
			URL:               regSrv.URL,
			RegistrationPath:  "/register",
			TokenBaoPath:      "kv/data/authentik/dcr",
			TokenBaoKey:       "token",
			AllowedNamespaces: []string{"tenant-a"},
		},
	}}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}

	_, err := r.Reconcile(ctx, req)
	require.NoError(t, err)
	require.Equal(t, 1, registrations, "first reconcile must register exactly once")

	secret := &corev1.Secret{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Name: "dcr-loop", Namespace: "tenant-a"}, secret))
	firstValue := string(secret.Data["client"])
	firstRV := secret.ResourceVersion

	// Second reconcile: same claim, no rotation due. A pre-B7 controller would
	// treat dcrClient as non-reusable and register a brand new client here,
	// rewriting the Secret and re-triggering Owns() forever (A-H2/S-H5 loop 1).
	_, err = r.Reconcile(ctx, req)
	require.NoError(t, err)
	require.Equal(t, 1, registrations, "second reconcile must NOT register a new client")

	require.NoError(t, cl.Get(ctx, types.NamespacedName{Name: "dcr-loop", Namespace: "tenant-a"}, secret))
	require.Equal(t, firstValue, string(secret.Data["client"]), "dcr value must be reused, not regenerated")
	require.Equal(t, firstRV, secret.ResourceVersion, "unchanged dcr value must not trigger a write")
}

// A-L4: flipping spec.immutable false→true with otherwise unchanged data must
// still mark the Secret immutable.
func TestSecurityRegression_AL4_ImmutableFlipWithUnchangedData_Applied(t *testing.T) {

	ctx := context.Background()
	scheme := newCtrlTestScheme(t)

	claim := basicRandomClaim("flip-immutable", "tenant-a", "flip-immutable", "Always")
	claim.Spec.Immutable = ptr.To(true)

	existingSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "flip-immutable",
			Namespace: "tenant-a",
			Labels: map[string]string{
				"secretfactory.io/managed":         "true",
				"secretfactory.io/claim-name":      "flip-immutable",
				"secretfactory.io/claim-namespace": "tenant-a",
			},
			Annotations: map[string]string{"secretfactory.io/controller-version": "v1alpha1"},
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{"key1": []byte("existing-value")},
	}
	require.NoError(t, controllerutil.SetControllerReference(claim, existingSecret, scheme))

	r, cl := newTestReconciler(t, claim, existingSecret)
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}

	_, err := r.Reconcile(ctx, req)
	require.NoError(t, err)

	fetched := &corev1.Secret{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Name: "flip-immutable", Namespace: "tenant-a"}, fetched))
	require.NotNil(t, fetched.Immutable, "spec.immutable=true must be applied even when data is unchanged")
	require.True(t, fetched.Immutable != nil && *fetched.Immutable)
}
