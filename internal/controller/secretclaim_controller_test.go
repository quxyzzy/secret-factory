package controller

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
	"github.com/quxyzzy/secret-factory/internal/config"
)

func newCtrlTestScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	require.NoError(t, secretfactoryv1alpha1.AddToScheme(scheme))
	require.NoError(t, corev1.AddToScheme(scheme))
	return scheme
}

func newTestReconciler(t *testing.T, objs ...client.Object) (*SecretClaimReconciler, client.Client) {
	t.Helper()
	scheme := newCtrlTestScheme(t)
	cl := fake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(&secretfactoryv1alpha1.SecretClaim{}).
		WithObjects(objs...).
		Build()
	r := &SecretClaimReconciler{
		Client:   cl,
		Scheme:   scheme,
		Recorder: &record.FakeRecorder{Events: make(chan string, 100)},
		Config:   &config.Config{},
	}
	return r, cl
}

func readyCondition(claim *secretfactoryv1alpha1.SecretClaim) *metav1.Condition {
	return meta.FindStatusCondition(claim.Status.Conditions, ReadyCondition)
}

func basicRandomClaim(name, ns, secretName, createMode string) *secretfactoryv1alpha1.SecretClaim {
	return &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: secretName,
			SecretType: corev1.SecretTypeOpaque,
			Immutable:  ptr.To(false),
			Policy:     secretfactoryv1alpha1.PolicySpec{CreateMode: createMode},
			Keys: []secretfactoryv1alpha1.KeySpec{
				{
					Name: "key1",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Random: &secretfactoryv1alpha1.RandomGenerator{Length: 32, Encoding: "base64"},
					},
				},
			},
		},
	}
}

// --- Invariant 2: pre-existing Secret with no ownerRef and no secretfactory
// labels (matrix/bridge-secrets) must stay Ready=True/SecretExistsUnmanaged and
// untouched, for both IfNotExists (steady state) ---

func TestReconcile_UnmanagedPreexistingSecret_IfNotExists_Untouched(t *testing.T) {
	ctx := context.Background()

	existingSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "bridge-secrets", Namespace: "matrix"},
		Type:       corev1.SecretTypeOpaque,
		Data:       map[string][]byte{"key1": []byte("original-value")},
	}
	claim := basicRandomClaim("bridge-claim", "matrix", "bridge-secrets", "IfNotExists")

	r, cl := newTestReconciler(t, existingSecret, claim)
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}

	originalRV := existingSecret.ResourceVersion

	result, err := r.Reconcile(ctx, req)
	require.NoError(t, err)
	require.Equal(t, ctrl.Result{}, result)

	fetched := &corev1.Secret{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Name: "bridge-secrets", Namespace: "matrix"}, fetched))
	require.Equal(t, originalRV, fetched.ResourceVersion, "secret must not be written to")
	require.Equal(t, "original-value", string(fetched.Data["key1"]))
	require.Empty(t, fetched.OwnerReferences)
	require.NotContains(t, fetched.Labels, "secretfactory.io/managed")

	updatedClaim := &secretfactoryv1alpha1.SecretClaim{}
	require.NoError(t, cl.Get(ctx, req.NamespacedName, updatedClaim))
	cond := readyCondition(updatedClaim)
	require.NotNil(t, cond)
	require.Equal(t, metav1.ConditionTrue, cond.Status)
	require.Equal(t, "SecretExistsUnmanaged", cond.Reason)

	// Second reconcile: still untouched, resourceVersion unchanged.
	result, err = r.Reconcile(ctx, req)
	require.NoError(t, err)
	require.Equal(t, ctrl.Result{}, result)
	refetched := &corev1.Secret{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Name: "bridge-secrets", Namespace: "matrix"}, refetched))
	require.Equal(t, originalRV, refetched.ResourceVersion)
}

func TestReconcile_UnmanagedPreexistingSecret_Always_Rejected(t *testing.T) {
	ctx := context.Background()

	existingSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "my-secret", Namespace: "test-ns-always"},
		Type:       corev1.SecretTypeOpaque,
		Data:       map[string][]byte{"key1": []byte("original-value")},
	}
	claim := basicRandomClaim("test-claim", "test-ns-always", "my-secret", "Always")

	r, cl := newTestReconciler(t, existingSecret, claim)
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}
	originalRV := existingSecret.ResourceVersion

	result, err := r.Reconcile(ctx, req)
	require.Error(t, err)
	require.True(t, isTerminal(err))
	require.Equal(t, ctrl.Result{}, result)

	fetched := &corev1.Secret{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Name: "my-secret", Namespace: "test-ns-always"}, fetched))
	require.Equal(t, originalRV, fetched.ResourceVersion)
	require.Equal(t, "original-value", string(fetched.Data["key1"]))

	updatedClaim := &secretfactoryv1alpha1.SecretClaim{}
	require.NoError(t, cl.Get(ctx, req.NamespacedName, updatedClaim))
	cond := readyCondition(updatedClaim)
	require.NotNil(t, cond)
	require.Equal(t, metav1.ConditionFalse, cond.Status)
	require.Equal(t, "SecretNotOwned", cond.Reason)
}

func isTerminal(err error) bool {
	return errors.Is(err, reconcile.TerminalError(nil))
}

// --- Ownership: Secret owned by a different controller ---

func TestReconcile_SecretOwnedByOther_Rejected(t *testing.T) {
	ctx := context.Background()

	otherOwner := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "other-owner", Namespace: "test-ns", UID: "other-uid"},
	}
	existingSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-secret",
			Namespace: "test-ns",
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion: "v1", Kind: "ConfigMap", Name: otherOwner.Name, UID: otherOwner.UID,
				Controller: ptr.To(true),
			}},
		},
		Data: map[string][]byte{"key1": []byte("original-value")},
	}
	claim := basicRandomClaim("test-claim", "test-ns", "my-secret", "IfNotExists")

	r, _ := newTestReconciler(t, existingSecret, claim)
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}

	result, err := r.Reconcile(ctx, req)
	require.Error(t, err)
	require.True(t, isTerminal(err))
	require.Equal(t, ctrl.Result{}, result)
}

// --- Adoption: unowned Secret with matching managed labels gets a controller ref ---

func TestReconcile_AdoptsLabeledUnownedSecret(t *testing.T) {
	ctx := context.Background()

	existingSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-secret",
			Namespace: "test-ns",
			Labels: map[string]string{
				"secretfactory.io/managed":         "true",
				"secretfactory.io/claim-name":      "test-claim",
				"secretfactory.io/claim-namespace": "test-ns",
			},
			Annotations: map[string]string{"secretfactory.io/controller-version": "v1alpha1"},
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{"key1": []byte("original-value")},
	}
	claim := basicRandomClaim("test-claim", "test-ns", "my-secret", "IfNotExists")

	r, cl := newTestReconciler(t, existingSecret, claim)
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}

	result, err := r.Reconcile(ctx, req)
	require.NoError(t, err)
	require.Equal(t, ctrl.Result{}, result)

	fetched := &corev1.Secret{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Name: "my-secret", Namespace: "test-ns"}, fetched))
	require.True(t, controllerutil.HasControllerReference(fetched))
	// IfNotExists + no rotation due: adopted but data left untouched.
	require.Equal(t, "original-value", string(fetched.Data["key1"]))
}

// --- Invariant 1: existing owned secret's data must be preserved across reconciles ---

func TestReconcile_ExistingOwnedSecretPreserved_IfNotExists(t *testing.T) {
	ctx := context.Background()

	claim := basicRandomClaim("test-claim", "test-ns", "my-secret", "IfNotExists")
	existingSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-secret",
			Namespace: "test-ns",
			Labels: map[string]string{
				"secretfactory.io/managed":         "true",
				"secretfactory.io/claim-name":      "test-claim",
				"secretfactory.io/claim-namespace": "test-ns",
			},
			Annotations: map[string]string{"secretfactory.io/controller-version": "v1alpha1"},
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{"key1": []byte("original-value")},
	}
	require.NoError(t, controllerutil.SetControllerReference(claim, existingSecret, newCtrlTestScheme(t)))

	r, cl := newTestReconciler(t, existingSecret, claim)
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}
	originalRV := existingSecret.ResourceVersion

	result, err := r.Reconcile(ctx, req)
	require.NoError(t, err)
	require.Equal(t, ctrl.Result{}, result)

	fetched := &corev1.Secret{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Name: "my-secret", Namespace: "test-ns"}, fetched))
	require.Equal(t, originalRV, fetched.ResourceVersion)
	require.Equal(t, "original-value", string(fetched.Data["key1"]))

	// Second reconcile: still untouched.
	result, err = r.Reconcile(ctx, req)
	require.NoError(t, err)
	require.Equal(t, ctrl.Result{}, result)
	refetched := &corev1.Secret{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Name: "my-secret", Namespace: "test-ns"}, refetched))
	require.Equal(t, originalRV, refetched.ResourceVersion)
}

// Always mode with a random key: since random is Reusable(), regenerated data
// equals existing data, so the second reconcile must not write (resourceVersion
// unchanged) - this covers the platform/bao-client-ca "identical bytes -> no write"
// invariant for the deterministic case exercisable without a live Bao/copy source.
func TestReconcile_AlwaysMode_NoWriteWhenDataUnchanged(t *testing.T) {
	ctx := context.Background()

	claim := basicRandomClaim("test-claim", "test-ns-always", "my-secret", "Always")
	existingSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "my-secret", Namespace: "test-ns-always"},
		Type:       corev1.SecretTypeOpaque,
		Data:       map[string][]byte{"key1": []byte("original-value")},
	}
	require.NoError(t, controllerutil.SetControllerReference(claim, existingSecret, newCtrlTestScheme(t)))
	existingSecret.Labels = map[string]string{
		"secretfactory.io/managed":         "true",
		"secretfactory.io/claim-name":      "test-claim",
		"secretfactory.io/claim-namespace": "test-ns-always",
	}
	existingSecret.Annotations = map[string]string{"secretfactory.io/controller-version": "v1alpha1"}

	r, cl := newTestReconciler(t, existingSecret, claim)
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}
	originalRV := existingSecret.ResourceVersion

	result, err := r.Reconcile(ctx, req)
	require.NoError(t, err)
	require.Equal(t, ctrl.Result{}, result)

	fetched := &corev1.Secret{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Name: "my-secret", Namespace: "test-ns-always"}, fetched))
	require.Equal(t, originalRV, fetched.ResourceVersion, "random generator reuses existing value; no write should occur")
}

func TestReconcile_SecretNotFound_Creates(t *testing.T) {
	ctx := context.Background()

	claim := basicRandomClaim("test-claim", "test-ns-notfound", "nonexistent-secret", "IfNotExists")
	r, cl := newTestReconciler(t, claim)
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}

	result, err := r.Reconcile(ctx, req)
	require.NoError(t, err)
	require.Equal(t, ctrl.Result{}, result)

	created := &corev1.Secret{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Name: "nonexistent-secret", Namespace: "test-ns-notfound"}, created))
	require.Equal(t, "true", created.Labels["secretfactory.io/managed"])
	require.Equal(t, "test-claim", created.Labels["secretfactory.io/claim-name"])
	require.Equal(t, "test-ns-notfound", created.Labels["secretfactory.io/claim-namespace"])
	require.Equal(t, "v1alpha1", created.Annotations["secretfactory.io/controller-version"])
	require.True(t, controllerutil.HasControllerReference(created))
}

// --- Namespace policy ---

func TestReconcile_NamespaceNotAllowed(t *testing.T) {
	ctx := context.Background()

	claim := basicRandomClaim("test-claim", "kube-system", "my-secret", "IfNotExists")
	r, cl := newTestReconciler(t, claim)
	r.Config = &config.Config{DeniedNamespaces: []string{"kube-system"}}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}

	result, err := r.Reconcile(ctx, req)
	require.Error(t, err)
	require.True(t, isTerminal(err))
	require.Equal(t, ctrl.Result{}, result)

	updatedClaim := &secretfactoryv1alpha1.SecretClaim{}
	require.NoError(t, cl.Get(ctx, req.NamespacedName, updatedClaim))
	cond := readyCondition(updatedClaim)
	require.NotNil(t, cond)
	require.Equal(t, "NamespaceNotAllowed", cond.Reason)

	err = cl.Get(ctx, types.NamespacedName{Name: "my-secret", Namespace: "kube-system"}, &corev1.Secret{})
	require.True(t, apierrors.IsNotFound(err), "secret must not be created for a denied namespace")
}

// --- TypeChangeUnsupported ---

// --- Policy denial: status message must never contain the denied source
// namespace/path (D6) ---

func TestReconcile_CopyPolicyDenied_MessageHasNoSourceDetails(t *testing.T) {
	ctx := context.Background()

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "test-claim", Namespace: "tenant-a"},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "my-secret",
			SecretType: corev1.SecretTypeOpaque,
			Immutable:  ptr.To(false),
			Policy:     secretfactoryv1alpha1.PolicySpec{CreateMode: "IfNotExists"},
			Keys: []secretfactoryv1alpha1.KeySpec{
				{
					Name: "key1",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Copy: &secretfactoryv1alpha1.CopyGenerator{
							Namespace: "kube-system-secrets-ns",
							Name:      "super-secret-source",
							Key:       "token",
						},
					},
				},
			},
		},
	}

	r, cl := newTestReconciler(t, claim)
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}

	result, err := r.Reconcile(ctx, req)
	require.Error(t, err)
	require.True(t, isTerminal(err))
	require.Equal(t, ctrl.Result{}, result)

	updatedClaim := &secretfactoryv1alpha1.SecretClaim{}
	require.NoError(t, cl.Get(ctx, req.NamespacedName, updatedClaim))
	cond := readyCondition(updatedClaim)
	require.NotNil(t, cond)
	require.Equal(t, "PolicyDenied", cond.Reason)
	require.NotContains(t, cond.Message, "kube-system-secrets-ns")
	require.NotContains(t, cond.Message, "super-secret-source")
}

// --- Always mode + bao/copy key requeues at RefreshInterval (8.8) ---

func TestReconcile_AlwaysModeWithCopyKey_RequeuesAtRefreshInterval(t *testing.T) {
	ctx := context.Background()

	sourceSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "source", Namespace: "same-ns"},
		Data:       map[string][]byte{"token": []byte("v")},
	}
	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "test-claim", Namespace: "same-ns"},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "my-secret",
			SecretType: corev1.SecretTypeOpaque,
			Immutable:  ptr.To(false),
			Policy:     secretfactoryv1alpha1.PolicySpec{CreateMode: "Always"},
			Keys: []secretfactoryv1alpha1.KeySpec{
				{
					Name: "key1",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Copy: &secretfactoryv1alpha1.CopyGenerator{
							Namespace: "same-ns",
							Name:      "source",
							Key:       "token",
						},
					},
				},
			},
		},
	}

	r, _ := newTestReconciler(t, claim, sourceSecret)
	r.Config.RefreshInterval = 15 * time.Minute
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}

	result, err := r.Reconcile(ctx, req)
	require.NoError(t, err)
	require.Equal(t, r.Config.RefreshInterval, result.RequeueAfter)
}

// --- NeedsStamp: adding rotation to an existing secret stamps LastRotation
// without rotating (A-M2) ---

func TestReconcile_RotationAddedToExisting_StampsWithoutRotating(t *testing.T) {
	ctx := context.Background()

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "test-claim", Namespace: "test-ns"},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "my-secret",
			SecretType: corev1.SecretTypeOpaque,
			Immutable:  ptr.To(false),
			Policy:     secretfactoryv1alpha1.PolicySpec{CreateMode: "IfNotExists"},
			Keys: []secretfactoryv1alpha1.KeySpec{
				{Name: "key1", Generator: &secretfactoryv1alpha1.GeneratorConfig{
					Random: &secretfactoryv1alpha1.RandomGenerator{Length: 32, Encoding: "base64"},
				}},
			},
			Rotation: &secretfactoryv1alpha1.RotationSpec{MaxAge: "24h"},
		},
	}
	existingSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-secret",
			Namespace: "test-ns",
			Labels: map[string]string{
				"secretfactory.io/managed":         "true",
				"secretfactory.io/claim-name":      "test-claim",
				"secretfactory.io/claim-namespace": "test-ns",
			},
			Annotations: map[string]string{"secretfactory.io/controller-version": "v1alpha1"},
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{"key1": []byte("original-value")},
	}
	require.NoError(t, controllerutil.SetControllerReference(claim, existingSecret, newCtrlTestScheme(t)))
	// claim.Status.Rotation is nil: rotation was just added, never stamped.

	r, cl := newTestReconciler(t, existingSecret, claim)
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}

	result, err := r.Reconcile(ctx, req)
	require.NoError(t, err)
	require.Greater(t, result.RequeueAfter, time.Duration(0))

	updatedClaim := &secretfactoryv1alpha1.SecretClaim{}
	require.NoError(t, cl.Get(ctx, req.NamespacedName, updatedClaim))
	require.NotNil(t, updatedClaim.Status.Rotation)
	require.NotNil(t, updatedClaim.Status.Rotation.LastRotation)
	require.EqualValues(t, 0, updatedClaim.Status.Rotation.RotationCount, "stamping must not count as a rotation")

	// The secret data itself must be untouched by the stamp-only pass.
	fetched := &corev1.Secret{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Name: "my-secret", Namespace: "test-ns"}, fetched))
	require.Equal(t, "original-value", string(fetched.Data["key1"]))
}

// --- APIReader fallback: an unlabeled pre-existing Secret invisible to the
// (label-filtered, per D3) cached Client must still be found via APIReader ---

func TestReconcile_UnmanagedSecret_FoundViaAPIReaderFallback(t *testing.T) {
	ctx := context.Background()

	scheme := newCtrlTestScheme(t)
	claim := basicRandomClaim("bridge-claim", "matrix", "bridge-secrets", "IfNotExists")
	// r.Client only knows about the claim - simulating a label-filtered cache
	// that never saw the unlabeled Secret.
	cachedClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(&secretfactoryv1alpha1.SecretClaim{}).
		WithObjects(claim).
		Build()

	existingSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "bridge-secrets", Namespace: "matrix"},
		Type:       corev1.SecretTypeOpaque,
		Data:       map[string][]byte{"key1": []byte("original-value")},
	}
	apiReaderClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(existingSecret).
		Build()

	r := &SecretClaimReconciler{
		Client:    cachedClient,
		APIReader: apiReaderClient,
		Scheme:    scheme,
		Recorder:  &record.FakeRecorder{Events: make(chan string, 100)},
		Config:    &config.Config{},
	}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}

	result, err := r.Reconcile(ctx, req)
	require.NoError(t, err)
	require.Equal(t, ctrl.Result{}, result)

	// Must not have attempted to create a Secret via the cached client.
	err = cachedClient.Get(ctx, types.NamespacedName{Name: "bridge-secrets", Namespace: "matrix"}, &corev1.Secret{})
	require.True(t, apierrors.IsNotFound(err))

	updatedClaim := &secretfactoryv1alpha1.SecretClaim{}
	require.NoError(t, cachedClient.Get(ctx, req.NamespacedName, updatedClaim))
	cond := readyCondition(updatedClaim)
	require.NotNil(t, cond)
	require.Equal(t, metav1.ConditionTrue, cond.Status)
	require.Equal(t, "SecretExistsUnmanaged", cond.Reason)
}

// --- IfNotExists + unmanaged Secret + manual rotate annotation -> SecretNotOwned,
// no write (8.5 case 4 treats an explicit rotate request the same as Always) ---

func TestReconcile_UnmanagedSecret_IfNotExists_RotateAnnotation_Rejected(t *testing.T) {
	ctx := context.Background()

	existingSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "my-secret", Namespace: "test-ns"},
		Type:       corev1.SecretTypeOpaque,
		Data:       map[string][]byte{"key1": []byte("original-value")},
	}
	claim := basicRandomClaim("test-claim", "test-ns", "my-secret", "IfNotExists")
	claim.Annotations = map[string]string{"secretfactory.io/rotate": "now"}

	r, cl := newTestReconciler(t, existingSecret, claim)
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}
	originalRV := existingSecret.ResourceVersion

	result, err := r.Reconcile(ctx, req)
	require.Error(t, err)
	require.True(t, isTerminal(err))
	require.Equal(t, ctrl.Result{}, result)

	fetched := &corev1.Secret{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Name: "my-secret", Namespace: "test-ns"}, fetched))
	require.Equal(t, originalRV, fetched.ResourceVersion)

	updatedClaim := &secretfactoryv1alpha1.SecretClaim{}
	require.NoError(t, cl.Get(ctx, req.NamespacedName, updatedClaim))
	require.Equal(t, "SecretNotOwned", readyCondition(updatedClaim).Reason)
}

// --- Manual rotate annotation with no spec.rotation configured still forces a
// one-off rotation (8.7), and the annotation is cleared afterwards so a second
// reconcile does not rotate again ---

func TestReconcile_ManualRotateAnnotation_NoSpecRotation(t *testing.T) {
	ctx := context.Background()

	claim := basicRandomClaim("test-claim", "test-ns", "my-secret", "Always")
	claim.Annotations = map[string]string{"secretfactory.io/rotate": "now"}
	existingSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-secret",
			Namespace: "test-ns",
			Labels: map[string]string{
				"secretfactory.io/managed":         "true",
				"secretfactory.io/claim-name":      "test-claim",
				"secretfactory.io/claim-namespace": "test-ns",
			},
			Annotations: map[string]string{"secretfactory.io/controller-version": "v1alpha1"},
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{"key1": []byte("original-value")},
	}
	require.NoError(t, controllerutil.SetControllerReference(claim, existingSecret, newCtrlTestScheme(t)))

	r, cl := newTestReconciler(t, existingSecret, claim)
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}

	_, err := r.Reconcile(ctx, req)
	require.NoError(t, err)

	updatedClaim := &secretfactoryv1alpha1.SecretClaim{}
	require.NoError(t, cl.Get(ctx, req.NamespacedName, updatedClaim))
	require.NotNil(t, updatedClaim.Status.Rotation)
	require.EqualValues(t, 1, updatedClaim.Status.Rotation.RotationCount)
	require.NotContains(t, updatedClaim.Annotations, "secretfactory.io/rotate")
	require.Equal(t, "SecretRotated", readyCondition(updatedClaim).Reason)

	// Second reconcile: annotation is gone, no spec.rotation - must not rotate again.
	_, err = r.Reconcile(ctx, req)
	require.NoError(t, err)
	reclaim := &secretfactoryv1alpha1.SecretClaim{}
	require.NoError(t, cl.Get(ctx, req.NamespacedName, reclaim))
	require.EqualValues(t, 1, reclaim.Status.Rotation.RotationCount, "must not rotate again without the annotation")
}

// --- A rotation that fails generation must not be recorded as done, so it's
// retried instead of skipped until the next window ---

func TestReconcile_FailedRotation_DoesNotPersistCount(t *testing.T) {
	ctx := context.Background()

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "test-claim", Namespace: "test-ns"},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "my-secret",
			SecretType: corev1.SecretTypeOpaque,
			Immutable:  ptr.To(false),
			Policy:     secretfactoryv1alpha1.PolicySpec{CreateMode: "Always"},
			Keys: []secretfactoryv1alpha1.KeySpec{
				{
					Name: "key1",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Copy: &secretfactoryv1alpha1.CopyGenerator{
							Namespace: "test-ns",
							Name:      "missing-source",
							Key:       "token",
						},
					},
				},
			},
			Rotation: &secretfactoryv1alpha1.RotationSpec{MaxAge: "1h"},
		},
	}
	twoHoursAgo := metav1.NewTime(time.Now().Add(-2 * time.Hour))
	claim.Status.Rotation = &secretfactoryv1alpha1.RotationStatus{LastRotation: &twoHoursAgo, RotationCount: 3}

	existingSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-secret",
			Namespace: "test-ns",
			Labels: map[string]string{
				"secretfactory.io/managed":         "true",
				"secretfactory.io/claim-name":      "test-claim",
				"secretfactory.io/claim-namespace": "test-ns",
			},
			Annotations: map[string]string{"secretfactory.io/controller-version": "v1alpha1"},
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{"key1": []byte("original-value")},
	}
	require.NoError(t, controllerutil.SetControllerReference(claim, existingSecret, newCtrlTestScheme(t)))

	r, cl := newTestReconciler(t, existingSecret, claim)
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}

	_, err := r.Reconcile(ctx, req)
	require.Error(t, err)

	updatedClaim := &secretfactoryv1alpha1.SecretClaim{}
	require.NoError(t, cl.Get(ctx, req.NamespacedName, updatedClaim))
	require.EqualValues(t, 3, updatedClaim.Status.Rotation.RotationCount, "failed rotation must not be recorded as done")
	require.Equal(t, twoHoursAgo.Unix(), updatedClaim.Status.Rotation.LastRotation.Unix())
}

func TestReconcile_TypeChangeRejected(t *testing.T) {
	ctx := context.Background()

	claim := basicRandomClaim("test-claim", "test-ns", "my-secret", "Always")
	claim.Spec.SecretType = corev1.SecretTypeTLS
	existingSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "my-secret", Namespace: "test-ns"},
		Type:       corev1.SecretTypeOpaque,
		Data:       map[string][]byte{"key1": []byte("v")},
	}
	require.NoError(t, controllerutil.SetControllerReference(claim, existingSecret, newCtrlTestScheme(t)))

	r, _ := newTestReconciler(t, existingSecret, claim)
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}

	result, err := r.Reconcile(ctx, req)
	require.Error(t, err)
	require.True(t, isTerminal(err))
	require.Equal(t, ctrl.Result{}, result)
}

func TestReconcile_SecretMetadata_AppliedAndRestored(t *testing.T) {
	ctx := context.Background()

	claim := basicRandomClaim("ca-claim", "platform", "client-ca", "Always")
	claim.Spec.SecretMetadata = &secretfactoryv1alpha1.SecretMetadata{
		Labels:      map[string]string{"cnpg.io/reload": "true"},
		Annotations: map[string]string{"example.com/note": "x"},
	}
	r, cl := newTestReconciler(t, claim)
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}
	key := types.NamespacedName{Name: "client-ca", Namespace: "platform"}

	_, err := r.Reconcile(ctx, req)
	require.NoError(t, err)
	secret := &corev1.Secret{}
	require.NoError(t, cl.Get(ctx, key, secret))
	require.Equal(t, "true", secret.Labels["cnpg.io/reload"])
	require.Equal(t, "true", secret.Labels["secretfactory.io/managed"])
	require.Equal(t, "x", secret.Annotations["example.com/note"])
	require.Equal(t, "v1alpha1", secret.Annotations["secretfactory.io/controller-version"])

	// A label stripped out-of-band is restored even though the data is unchanged.
	delete(secret.Labels, "cnpg.io/reload")
	secret.Labels["unrelated"] = "kept"
	require.NoError(t, cl.Update(ctx, secret))
	_, err = r.Reconcile(ctx, req)
	require.NoError(t, err)
	require.NoError(t, cl.Get(ctx, key, secret))
	require.Equal(t, "true", secret.Labels["cnpg.io/reload"])
	require.Equal(t, "kept", secret.Labels["unrelated"])
}
