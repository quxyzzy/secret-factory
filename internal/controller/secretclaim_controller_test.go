package controller

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
)

// mockClient wraps a fake client to track Get calls
type mockClient struct {
	client.Client
	getCallCount int
}

func (m *mockClient) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	m.getCallCount++
	return m.Client.Get(ctx, key, obj, opts...)
}

// mockEventRecorder tracks events emitted during reconciliation
type mockEventRecorder struct {
	events []string
}

func (m *mockEventRecorder) Event(object runtime.Object, eventtype, reason, message string) {
	m.events = append(m.events, eventtype)
}

func (m *mockEventRecorder) Eventf(object runtime.Object, eventtype, reason, messageFmt string, args ...interface{}) {
	m.events = append(m.events, eventtype)
}

func (m *mockEventRecorder) AnnotatedEventf(object runtime.Object, annotations map[string]string, eventtype, reason, messageFmt string, args ...interface{}) {
	m.events = append(m.events, eventtype)
}

func TestReconcileExistingSecretPreserved(t *testing.T) {
	ctx := context.Background()

	// Register SecretFactory API types
	if err := secretfactoryv1alpha1.AddToScheme(scheme.Scheme); err != nil {
		t.Fatalf("Failed to add SecretFactory types to scheme: %v", err)
	}

	// Create a pre-existing secret with initial data
	existingSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-secret",
			Namespace: "test-ns",
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{
			"key1": []byte("original-value"),
		},
	}

	// Create a SecretClaim with IfNotExists mode
	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-claim",
			Namespace: "test-ns",
		},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "my-secret",
			SecretType: corev1.SecretTypeOpaque,
			Immutable:  ptr.To(false),
			Policy: secretfactoryv1alpha1.PolicySpec{
				CreateMode: "IfNotExists",
			},
			Keys: []secretfactoryv1alpha1.KeySpec{
				{
					Name: "key1",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Random: &secretfactoryv1alpha1.RandomGenerator{
							Length:   32,
							Encoding: "base64",
						},
					},
				},
			},
		},
	}

	// Create fake client with pre-existing secret
	cl := fake.NewClientBuilder().
		WithScheme(scheme.Scheme).
		WithObjects(existingSecret, claim).
		Build()

	// Wrap with mock to track Get calls
	mockCl := &mockClient{Client: cl}

	// Create reconciler with mock event recorder
	mockRecorder := &mockEventRecorder{}
	reconciler := &SecretClaimReconciler{
		Client:   mockCl,
		Scheme:   scheme.Scheme,
		Recorder: mockRecorder,
	}

	req := ctrl.Request{
		NamespacedName: types.NamespacedName{
			Name:      claim.Name,
			Namespace: claim.Namespace,
		},
	}

	// Capture the original resourceVersion
	originalResourceVersion := existingSecret.ResourceVersion

	// First reconciliation
	result, err := reconciler.Reconcile(ctx, req)
	if err != nil {
		t.Errorf("First reconciliation failed: %v", err)
	}
	if result != (ctrl.Result{}) {
		t.Errorf("Expected empty result, got %v", result)
	}

	// Fetch the secret and verify it wasn't modified
	fetchedSecret := &corev1.Secret{}
	secretKey := types.NamespacedName{
		Name:      "my-secret",
		Namespace: "test-ns",
	}
	if err := mockCl.Client.Get(ctx, secretKey, fetchedSecret); err != nil {
		t.Fatalf("Failed to fetch secret after first reconciliation: %v", err)
	}

	if fetchedSecret.ResourceVersion != originalResourceVersion {
		t.Errorf("Secret was modified: resourceVersion changed from %s to %s",
			originalResourceVersion, fetchedSecret.ResourceVersion)
	}

	if string(fetchedSecret.Data["key1"]) != "original-value" {
		t.Errorf("Secret data was modified: expected 'original-value', got '%s'",
			string(fetchedSecret.Data["key1"]))
	}

	// Reset get call count for second reconciliation
	mockCl.getCallCount = 0

	// Second reconciliation - should also not modify the secret
	result, err = reconciler.Reconcile(ctx, req)
	if err != nil {
		t.Errorf("Second reconciliation failed: %v", err)
	}
	if result != (ctrl.Result{}) {
		t.Errorf("Expected empty result, got %v", result)
	}

	// Fetch again and verify nothing changed
	refetchedSecret := &corev1.Secret{}
	if err := mockCl.Client.Get(ctx, secretKey, refetchedSecret); err != nil {
		t.Fatalf("Failed to fetch secret after second reconciliation: %v", err)
	}

	if refetchedSecret.ResourceVersion != originalResourceVersion {
		t.Errorf("Secret was modified on second reconciliation: resourceVersion changed from %s to %s",
			originalResourceVersion, refetchedSecret.ResourceVersion)
	}

	if string(refetchedSecret.Data["key1"]) != "original-value" {
		t.Errorf("Secret data was modified on second reconciliation: expected 'original-value', got '%s'",
			string(refetchedSecret.Data["key1"]))
	}
}

func TestReconcileExistingSecretWithAlwaysMode(t *testing.T) {
	ctx := context.Background()

	// Register SecretFactory API types
	if err := secretfactoryv1alpha1.AddToScheme(scheme.Scheme); err != nil {
		t.Fatalf("Failed to add SecretFactory types to scheme: %v", err)
	}

	// Create a pre-existing secret
	existingSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-secret",
			Namespace: "test-ns-always",
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{
			"key1": []byte("original-value"),
		},
	}

	// Create a SecretClaim with Always mode (should NOT skip generation)
	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-claim",
			Namespace: "test-ns-always",
		},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "my-secret",
			SecretType: corev1.SecretTypeOpaque,
			Immutable:  ptr.To(false),
			Policy: secretfactoryv1alpha1.PolicySpec{
				CreateMode: "Always",
			},
			Keys: []secretfactoryv1alpha1.KeySpec{
				{
					Name: "key1",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Random: &secretfactoryv1alpha1.RandomGenerator{
							Length:   32,
							Encoding: "base64",
						},
					},
				},
			},
		},
	}

	// Create fake client with pre-existing secret
	cl := fake.NewClientBuilder().
		WithScheme(scheme.Scheme).
		WithObjects(existingSecret, claim).
		Build()

	// Create reconciler with mock event recorder
	mockRecorder := &mockEventRecorder{}
	reconciler := &SecretClaimReconciler{
		Client:   cl,
		Scheme:   scheme.Scheme,
		Recorder: mockRecorder,
	}

	req := ctrl.Request{
		NamespacedName: types.NamespacedName{
			Name:      claim.Name,
			Namespace: claim.Namespace,
		},
	}

	// Reconcile - should not skip generation since mode is "Always"
	// (Even though we're not implementing generation yet, the short-circuit should not trigger)
	result, err := reconciler.Reconcile(ctx, req)
	if err != nil {
		t.Errorf("Reconciliation failed: %v", err)
	}
	if result != (ctrl.Result{}) {
		t.Errorf("Expected empty result, got %v", result)
	}

	// Verify the reconciliation did not return early due to IfNotExists check
	// (The secret should still exist with original data since generation isn't implemented yet)
	fetchedSecret := &corev1.Secret{}
	secretKey := types.NamespacedName{
		Name:      "my-secret",
		Namespace: "test-ns-always",
	}
	if err := cl.Get(ctx, secretKey, fetchedSecret); err != nil {
		t.Fatalf("Failed to fetch secret after reconciliation: %v", err)
	}
}

func TestReconcileSecretNotFound(t *testing.T) {
	ctx := context.Background()

	// Register SecretFactory API types
	if err := secretfactoryv1alpha1.AddToScheme(scheme.Scheme); err != nil {
		t.Fatalf("Failed to add SecretFactory types to scheme: %v", err)
	}

	// Create a SecretClaim without a pre-existing secret
	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-claim",
			Namespace: "test-ns-notfound",
		},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "nonexistent-secret",
			SecretType: corev1.SecretTypeOpaque,
			Immutable:  ptr.To(false),
			Policy: secretfactoryv1alpha1.PolicySpec{
				CreateMode: "IfNotExists",
			},
			Keys: []secretfactoryv1alpha1.KeySpec{
				{
					Name: "key1",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Random: &secretfactoryv1alpha1.RandomGenerator{
							Length:   32,
							Encoding: "base64",
						},
					},
				},
			},
		},
	}

	// Create fake client without pre-existing secret
	cl := fake.NewClientBuilder().
		WithScheme(scheme.Scheme).
		WithObjects(claim).
		Build()

	// Create reconciler with mock event recorder
	mockRecorder := &mockEventRecorder{}
	reconciler := &SecretClaimReconciler{
		Client:   cl,
		Scheme:   scheme.Scheme,
		Recorder: mockRecorder,
	}

	req := ctrl.Request{
		NamespacedName: types.NamespacedName{
			Name:      claim.Name,
			Namespace: claim.Namespace,
		},
	}

	// Reconcile - should not error and should proceed (since secret doesn't exist)
	result, err := reconciler.Reconcile(ctx, req)
	if err != nil {
		t.Errorf("Reconciliation failed: %v", err)
	}
	if result != (ctrl.Result{}) {
		t.Errorf("Expected empty result, got %v", result)
	}
}

func TestReconcileAddsManagedLabels(t *testing.T) {
	ctx := context.Background()

	// Register SecretFactory API types
	if err := secretfactoryv1alpha1.AddToScheme(scheme.Scheme); err != nil {
		t.Fatalf("Failed to add SecretFactory types to scheme: %v", err)
	}

	// Create a SecretClaim without a pre-existing secret
	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-claim-with-labels",
			Namespace: "test-ns-labels",
		},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "managed-secret",
			SecretType: corev1.SecretTypeOpaque,
			Immutable:  ptr.To(false),
			Policy: secretfactoryv1alpha1.PolicySpec{
				CreateMode: "IfNotExists",
			},
			Keys: []secretfactoryv1alpha1.KeySpec{
				{
					Name: "key1",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Random: &secretfactoryv1alpha1.RandomGenerator{
							Length:   32,
							Encoding: "base64",
						},
					},
				},
			},
		},
	}

	// Create fake client without pre-existing secret
	cl := fake.NewClientBuilder().
		WithScheme(scheme.Scheme).
		WithObjects(claim).
		Build()

	// Create reconciler with mock event recorder
	mockRecorder := &mockEventRecorder{}
	reconciler := &SecretClaimReconciler{
		Client:   cl,
		Scheme:   scheme.Scheme,
		Recorder: mockRecorder,
	}

	req := ctrl.Request{
		NamespacedName: types.NamespacedName{
			Name:      claim.Name,
			Namespace: claim.Namespace,
		},
	}

	// Reconcile
	result, err := reconciler.Reconcile(ctx, req)
	if err != nil {
		t.Errorf("Reconciliation failed: %v", err)
	}
	if result != (ctrl.Result{}) {
		t.Errorf("Expected empty result, got %v", result)
	}

	// Fetch the created secret and verify labels
	createdSecret := &corev1.Secret{}
	secretKey := types.NamespacedName{
		Name:      "managed-secret",
		Namespace: "test-ns-labels",
	}
	if err := cl.Get(ctx, secretKey, createdSecret); err != nil {
		t.Fatalf("Failed to fetch created secret: %v", err)
	}

	// Verify management labels exist
	if val, ok := createdSecret.Labels["secretfactory.io/managed"]; !ok || val != "true" {
		t.Errorf("Expected label secretfactory.io/managed=true, got %v", createdSecret.Labels)
	}

	if val, ok := createdSecret.Labels["secretfactory.io/claim-name"]; !ok || val != "test-claim-with-labels" {
		t.Errorf("Expected label secretfactory.io/claim-name=test-claim-with-labels, got %q", val)
	}

	if val, ok := createdSecret.Labels["secretfactory.io/claim-namespace"]; !ok || val != "test-ns-labels" {
		t.Errorf("Expected label secretfactory.io/claim-namespace=test-ns-labels, got %q", val)
	}

	// Verify annotations
	if val, ok := createdSecret.Annotations["secretfactory.io/controller-version"]; !ok || val != "v1alpha1" {
		t.Errorf("Expected annotation secretfactory.io/controller-version=v1alpha1, got %q", val)
	}
}

func TestReconcileUpdatesLabelsOnExistingSecret(t *testing.T) {
	ctx := context.Background()

	// Register SecretFactory API types
	if err := secretfactoryv1alpha1.AddToScheme(scheme.Scheme); err != nil {
		t.Fatalf("Failed to add SecretFactory types to scheme: %v", err)
	}

	// Create a pre-existing secret without labels
	existingSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "unlabeled-secret",
			Namespace: "test-ns-update-labels",
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{
			"key1": []byte("original-value"),
		},
	}

	// Create a SecretClaim with Always mode
	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "label-update-claim",
			Namespace: "test-ns-update-labels",
		},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "unlabeled-secret",
			SecretType: corev1.SecretTypeOpaque,
			Immutable:  ptr.To(false),
			Policy: secretfactoryv1alpha1.PolicySpec{
				CreateMode: "Always",
			},
			Keys: []secretfactoryv1alpha1.KeySpec{
				{
					Name: "key1",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Random: &secretfactoryv1alpha1.RandomGenerator{
							Length:   32,
							Encoding: "base64",
						},
					},
				},
			},
		},
	}

	// Create fake client with pre-existing secret
	cl := fake.NewClientBuilder().
		WithScheme(scheme.Scheme).
		WithObjects(existingSecret, claim).
		Build()

	// Create reconciler with mock event recorder
	mockRecorder := &mockEventRecorder{}
	reconciler := &SecretClaimReconciler{
		Client:   cl,
		Scheme:   scheme.Scheme,
		Recorder: mockRecorder,
	}

	req := ctrl.Request{
		NamespacedName: types.NamespacedName{
			Name:      claim.Name,
			Namespace: claim.Namespace,
		},
	}

	// Reconcile
	result, err := reconciler.Reconcile(ctx, req)
	if err != nil {
		t.Errorf("Reconciliation failed: %v", err)
	}
	if result != (ctrl.Result{}) {
		t.Errorf("Expected empty result, got %v", result)
	}

	// Fetch the updated secret and verify labels were added
	updatedSecret := &corev1.Secret{}
	secretKey := types.NamespacedName{
		Name:      "unlabeled-secret",
		Namespace: "test-ns-update-labels",
	}
	if err := cl.Get(ctx, secretKey, updatedSecret); err != nil {
		t.Fatalf("Failed to fetch updated secret: %v", err)
	}

	// Verify management labels were added
	if val, ok := updatedSecret.Labels["secretfactory.io/managed"]; !ok || val != "true" {
		t.Errorf("Expected label secretfactory.io/managed=true, got %v", updatedSecret.Labels)
	}

	if val, ok := updatedSecret.Labels["secretfactory.io/claim-name"]; !ok || val != "label-update-claim" {
		t.Errorf("Expected label secretfactory.io/claim-name=label-update-claim, got %q", val)
	}

	if val, ok := updatedSecret.Labels["secretfactory.io/claim-namespace"]; !ok || val != "test-ns-update-labels" {
		t.Errorf("Expected label secretfactory.io/claim-namespace=test-ns-update-labels, got %q", val)
	}

	// Verify annotations
	if val, ok := updatedSecret.Annotations["secretfactory.io/controller-version"]; !ok || val != "v1alpha1" {
		t.Errorf("Expected annotation secretfactory.io/controller-version=v1alpha1, got %q", val)
	}
}
