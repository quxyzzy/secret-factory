package controller

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
)

// TestReconcile_MigrateUnmanagedSecret_RecoversAfterDelete reproduces the v0.5.2
// live-cluster bug: migrating an existing unmanaged Secret to a SecretClaim with the
// same spec.secretName leaves the claim stuck Ready=False/SecretNotOwned even after
// the old Secret is pruned, because nothing re-enqueues the claim. The fix is the
// targetSecretIndexField watch mapping (watches.go) - this test exercises only the
// Reconcile half: the enqueue itself is covered by TestMapSourceSecretToClaims_TargetSecret.
func TestReconcile_MigrateUnmanagedSecret_RecoversAfterDelete(t *testing.T) {
	ctx := context.Background()

	existingSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "t10", Namespace: "test-ns-migrate"},
		Type:       corev1.SecretTypeOpaque,
		Data:       map[string][]byte{"key1": []byte("original-value")},
	}
	claim := basicRandomClaim("t10", "test-ns-migrate", "t10", "Always")

	r, cl := newTestReconciler(t, existingSecret, claim)
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: claim.Name, Namespace: claim.Namespace}}

	// Step 1: claim applied while the old unmanaged Secret still exists -> terminal
	// SecretNotOwned, exactly as observed live.
	result, err := r.Reconcile(ctx, req)
	require.Error(t, err)
	require.True(t, isTerminal(err))
	require.Equal(t, ctrl.Result{}, result)

	updatedClaim := &secretfactoryv1alpha1.SecretClaim{}
	require.NoError(t, cl.Get(ctx, req.NamespacedName, updatedClaim))
	cond := readyCondition(updatedClaim)
	require.NotNil(t, cond)
	require.Equal(t, metav1.ConditionFalse, cond.Status)
	require.Equal(t, "SecretNotOwned", cond.Reason)

	// Step 2: Flux (or the user) prunes the old Secret out of band.
	require.NoError(t, cl.Delete(ctx, existingSecret))

	// Step 3: the watch fix enqueues the claim on this delete event; simulate that by
	// reconciling again - the target Secret should now be created and owned.
	result, err = r.Reconcile(ctx, req)
	require.NoError(t, err)
	require.Equal(t, ctrl.Result{}, result)

	created := &corev1.Secret{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Name: "t10", Namespace: "test-ns-migrate"}, created))
	require.NotEmpty(t, created.OwnerReferences)
	require.Equal(t, "SecretClaim", created.OwnerReferences[0].Kind)
	require.Equal(t, claim.Name, created.OwnerReferences[0].Name)

	finalClaim := &secretfactoryv1alpha1.SecretClaim{}
	require.NoError(t, cl.Get(ctx, req.NamespacedName, finalClaim))
	finalCond := readyCondition(finalClaim)
	require.NotNil(t, finalCond)
	require.Equal(t, metav1.ConditionTrue, finalCond.Status)
	require.Equal(t, "SecretCreated", finalCond.Reason)
}
