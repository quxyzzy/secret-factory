package controller

import (
	"context"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
)

func TestReconcileWithRotationDue(t *testing.T) {
	scheme := runtime.NewScheme()
	secretfactoryv1alpha1.AddToScheme(scheme)
	corev1.AddToScheme(scheme)

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "rotation-test",
			Namespace: "default",
		},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "rotation-test",
			Keys: []secretfactoryv1alpha1.KeySpec{
				{
					Name: "password",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Password: &secretfactoryv1alpha1.PasswordGenerator{
							Length: 32,
						},
					},
				},
			},
			Rotation: &secretfactoryv1alpha1.RotationSpec{
				MaxAge: "1h",
			},
		},
	}

	// Pre-existing secret and rotation status (rotated 2 hours ago)
	twoHoursAgo := metav1.NewTime(time.Now().Add(-2 * time.Hour))
	existingSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "rotation-test",
			Namespace: "default",
		},
		Data: map[string][]byte{
			"password": []byte("old-password"),
		},
	}

	claim.Status.Rotation = &secretfactoryv1alpha1.RotationStatus{
		LastRotation:  &twoHoursAgo,
		RotationCount: 0,
	}

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(&secretfactoryv1alpha1.SecretClaim{}).
		WithObjects(claim, existingSecret).
		Build()

	mockRecorder := &record.FakeRecorder{Events: make(chan string, 100)}
	r := &SecretClaimReconciler{
		Client:            fakeClient,
		Scheme:            scheme,
		Recorder:          mockRecorder,
		AllowedNamespaces: []string{},
	}

	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "rotation-test", Namespace: "default"},
	})

	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	// Should requeue for next rotation
	if result.RequeueAfter <= 0 {
		t.Errorf("expected RequeueAfter > 0, got %v", result.RequeueAfter)
	}

	// Check rotation status was updated
	updatedClaim := &secretfactoryv1alpha1.SecretClaim{}
	if err := fakeClient.Get(context.Background(), types.NamespacedName{Name: "rotation-test", Namespace: "default"}, updatedClaim); err != nil {
		t.Errorf("failed to get updated claim: %v", err)
	}

	if updatedClaim.Status.Rotation == nil {
		t.Errorf("expected rotation status to be set")
	} else if updatedClaim.Status.Rotation.RotationCount != 1 {
		t.Errorf("expected rotationCount=1, got %d", updatedClaim.Status.Rotation.RotationCount)
	}
}

func TestReconcileWithRotationNotDue(t *testing.T) {
	scheme := runtime.NewScheme()
	secretfactoryv1alpha1.AddToScheme(scheme)
	corev1.AddToScheme(scheme)

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "rotation-test",
			Namespace: "default",
		},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "rotation-test",
			Keys: []secretfactoryv1alpha1.KeySpec{
				{
					Name: "password",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Password: &secretfactoryv1alpha1.PasswordGenerator{
							Length: 32,
						},
					},
				},
			},
			Rotation: &secretfactoryv1alpha1.RotationSpec{
				MaxAge: "24h",
			},
		},
	}

	// Rotated 1 hour ago (not due yet)
	oneHourAgo := metav1.NewTime(time.Now().Add(-1 * time.Hour))
	existingSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "rotation-test",
			Namespace: "default",
		},
		Data: map[string][]byte{
			"password": []byte("current-password"),
		},
	}

	claim.Status.Rotation = &secretfactoryv1alpha1.RotationStatus{
		LastRotation:  &oneHourAgo,
		RotationCount: 1,
	}

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(&secretfactoryv1alpha1.SecretClaim{}).
		WithObjects(claim, existingSecret).
		Build()

	mockRecorder := &record.FakeRecorder{Events: make(chan string, 100)}
	r := &SecretClaimReconciler{
		Client:            fakeClient,
		Scheme:            scheme,
		Recorder:          mockRecorder,
		AllowedNamespaces: []string{},
	}

	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "rotation-test", Namespace: "default"},
	})

	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	// Should requeue for next rotation (not due, so skip generation but still schedule)
	if result.RequeueAfter <= 0 {
		t.Errorf("expected RequeueAfter > 0, got %v", result.RequeueAfter)
	}

	// Check rotation count wasn't incremented
	updatedClaim := &secretfactoryv1alpha1.SecretClaim{}
	if err := fakeClient.Get(context.Background(), types.NamespacedName{Name: "rotation-test", Namespace: "default"}, updatedClaim); err != nil {
		t.Errorf("failed to get updated claim: %v", err)
	}

	if updatedClaim.Status.Rotation.RotationCount != 1 {
		t.Errorf("expected rotationCount to remain 1, got %d", updatedClaim.Status.Rotation.RotationCount)
	}
}

func TestReconcileWithScheduleRotation(t *testing.T) {
	scheme := runtime.NewScheme()
	secretfactoryv1alpha1.AddToScheme(scheme)
	corev1.AddToScheme(scheme)

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "rotation-test",
			Namespace: "default",
		},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "rotation-test",
			Keys: []secretfactoryv1alpha1.KeySpec{
				{
					Name: "password",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Password: &secretfactoryv1alpha1.PasswordGenerator{
							Length: 32,
						},
					},
				},
			},
			Rotation: &secretfactoryv1alpha1.RotationSpec{
				Schedule: "0 0 * * *", // daily at midnight
			},
		},
	}

	// Rotated 25 hours ago (schedule-based rotation due)
	twentyFiveHoursAgo := metav1.NewTime(time.Now().Add(-25 * time.Hour))
	existingSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "rotation-test",
			Namespace: "default",
		},
		Data: map[string][]byte{
			"password": []byte("old-password"),
		},
	}

	claim.Status.Rotation = &secretfactoryv1alpha1.RotationStatus{
		LastRotation:  &twentyFiveHoursAgo,
		RotationCount: 0,
	}

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(&secretfactoryv1alpha1.SecretClaim{}).
		WithObjects(claim, existingSecret).
		Build()

	mockRecorder := &record.FakeRecorder{Events: make(chan string, 100)}
	r := &SecretClaimReconciler{
		Client:            fakeClient,
		Scheme:            scheme,
		Recorder:          mockRecorder,
		AllowedNamespaces: []string{},
	}

	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "rotation-test", Namespace: "default"},
	})

	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	if result.RequeueAfter <= 0 {
		t.Errorf("expected RequeueAfter > 0 for next scheduled rotation, got %v", result.RequeueAfter)
	}

	updatedClaim := &secretfactoryv1alpha1.SecretClaim{}
	if err := fakeClient.Get(context.Background(), types.NamespacedName{Name: "rotation-test", Namespace: "default"}, updatedClaim); err != nil {
		t.Errorf("failed to get updated claim: %v", err)
	}

	if updatedClaim.Status.Rotation.RotationCount != 1 {
		t.Errorf("expected rotationCount=1 after schedule rotation, got %d", updatedClaim.Status.Rotation.RotationCount)
	}
}

func TestReconcileWithManualTrigger(t *testing.T) {
	scheme := runtime.NewScheme()
	secretfactoryv1alpha1.AddToScheme(scheme)
	corev1.AddToScheme(scheme)

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "rotation-test",
			Namespace: "default",
			Annotations: map[string]string{
				"secretfactory.io/rotate": "now",
			},
		},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "rotation-test",
			Keys: []secretfactoryv1alpha1.KeySpec{
				{
					Name: "password",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Password: &secretfactoryv1alpha1.PasswordGenerator{
							Length: 32,
						},
					},
				},
			},
			Rotation: &secretfactoryv1alpha1.RotationSpec{
				MaxAge: "720h", // 30 days
			},
		},
	}

	// Rotated 1 hour ago (not due by maxAge, but manual trigger)
	oneHourAgo := metav1.NewTime(time.Now().Add(-1 * time.Hour))
	existingSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "rotation-test",
			Namespace: "default",
		},
		Data: map[string][]byte{
			"password": []byte("current-password"),
		},
	}

	claim.Status.Rotation = &secretfactoryv1alpha1.RotationStatus{
		LastRotation:  &oneHourAgo,
		RotationCount: 0,
	}

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(&secretfactoryv1alpha1.SecretClaim{}).
		WithObjects(claim, existingSecret).
		Build()

	mockRecorder := &record.FakeRecorder{Events: make(chan string, 100)}
	r := &SecretClaimReconciler{
		Client:            fakeClient,
		Scheme:            scheme,
		Recorder:          mockRecorder,
		AllowedNamespaces: []string{},
	}

	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "rotation-test", Namespace: "default"},
	})

	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	if result.RequeueAfter <= 0 {
		t.Errorf("expected RequeueAfter > 0, got %v", result.RequeueAfter)
	}

	updatedClaim := &secretfactoryv1alpha1.SecretClaim{}
	if err := fakeClient.Get(context.Background(), types.NamespacedName{Name: "rotation-test", Namespace: "default"}, updatedClaim); err != nil {
		t.Errorf("failed to get updated claim: %v", err)
	}

	// Should have incremented rotation count despite not being due
	if updatedClaim.Status.Rotation.RotationCount != 1 {
		t.Errorf("expected rotationCount=1 after manual trigger, got %d", updatedClaim.Status.Rotation.RotationCount)
	}

	// Annotation should be cleared
	if _, ok := updatedClaim.Annotations["secretfactory.io/rotate"]; ok {
		t.Errorf("expected rotation trigger annotation to be cleared")
	}
}

func TestReconcileNoRotationBackwardCompat(t *testing.T) {
	scheme := runtime.NewScheme()
	secretfactoryv1alpha1.AddToScheme(scheme)
	corev1.AddToScheme(scheme)

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "no-rotation-test",
			Namespace: "default",
		},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "no-rotation-test",
			Keys: []secretfactoryv1alpha1.KeySpec{
				{
					Name: "password",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Password: &secretfactoryv1alpha1.PasswordGenerator{
							Length: 32,
						},
					},
				},
			},
			Policy: secretfactoryv1alpha1.PolicySpec{
				CreateMode: "IfNotExists",
			},
			// No rotation field
		},
	}

	existingSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "no-rotation-test",
			Namespace: "default",
		},
		Data: map[string][]byte{
			"password": []byte("some-password"),
		},
	}

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(&secretfactoryv1alpha1.SecretClaim{}).
		WithObjects(claim, existingSecret).
		Build()

	mockRecorder := &record.FakeRecorder{Events: make(chan string, 100)}
	r := &SecretClaimReconciler{
		Client:            fakeClient,
		Scheme:            scheme,
		Recorder:          mockRecorder,
		AllowedNamespaces: []string{},
	}

	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "no-rotation-test", Namespace: "default"},
	})

	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	// Should skip generation and not requeue
	if result.RequeueAfter != 0 {
		t.Errorf("expected no requeue for non-rotated claim, got RequeueAfter=%v", result.RequeueAfter)
	}

	// Status should have Ready condition set
	updatedClaim := &secretfactoryv1alpha1.SecretClaim{}
	if err := fakeClient.Get(context.Background(), types.NamespacedName{Name: "no-rotation-test", Namespace: "default"}, updatedClaim); err != nil {
		t.Errorf("failed to get updated claim: %v", err)
	}

	if updatedClaim.Status.SecretRef == nil || updatedClaim.Status.SecretRef.Name != "no-rotation-test" {
		t.Errorf("expected SecretRef to be set")
	}
}
