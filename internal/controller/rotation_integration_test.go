package controller

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
	"github.com/quxyzzy/secret-factory/internal/config"
)

func TestReconcileWithRotationDue(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, secretfactoryv1alpha1.AddToScheme(scheme))
	require.NoError(t, corev1.AddToScheme(scheme))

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
			Labels: map[string]string{
				"secretfactory.io/managed":         "true",
				"secretfactory.io/claim-name":      "rotation-test",
				"secretfactory.io/claim-namespace": "default",
			},
			Annotations: map[string]string{"secretfactory.io/controller-version": "v1alpha1"},
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{
			"password": []byte("old-password"),
		},
	}
	require.NoError(t, controllerutil.SetControllerReference(claim, existingSecret, scheme))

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
		Client:   fakeClient,
		Scheme:   scheme,
		Recorder: mockRecorder,
		Config:   &config.Config{},
	}

	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "rotation-test", Namespace: "default"},
	})

	require.NoError(t, err)
	require.Greater(t, result.RequeueAfter, time.Duration(0), "expected RequeueAfter > 0")

	updatedClaim := &secretfactoryv1alpha1.SecretClaim{}
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "rotation-test", Namespace: "default"}, updatedClaim))
	require.NotNil(t, updatedClaim.Status.Rotation)
	require.EqualValues(t, 1, updatedClaim.Status.Rotation.RotationCount)

	cond := readyCondition(updatedClaim)
	require.NotNil(t, cond)
	require.Equal(t, "SecretRotated", cond.Reason)
}

func TestReconcileWithRotationNotDue(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, secretfactoryv1alpha1.AddToScheme(scheme))
	require.NoError(t, corev1.AddToScheme(scheme))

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
			Labels: map[string]string{
				"secretfactory.io/managed":         "true",
				"secretfactory.io/claim-name":      "rotation-test",
				"secretfactory.io/claim-namespace": "default",
			},
			Annotations: map[string]string{"secretfactory.io/controller-version": "v1alpha1"},
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{
			"password": []byte("current-password"),
		},
	}
	require.NoError(t, controllerutil.SetControllerReference(claim, existingSecret, scheme))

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
		Client:   fakeClient,
		Scheme:   scheme,
		Recorder: mockRecorder,
		Config:   &config.Config{},
	}

	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "rotation-test", Namespace: "default"},
	})

	require.NoError(t, err)
	require.Greater(t, result.RequeueAfter, time.Duration(0), "expected RequeueAfter > 0")

	updatedClaim := &secretfactoryv1alpha1.SecretClaim{}
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "rotation-test", Namespace: "default"}, updatedClaim))
	require.EqualValues(t, 1, updatedClaim.Status.Rotation.RotationCount, "rotation count should not have incremented")
}

func TestReconcileWithScheduleRotation(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, secretfactoryv1alpha1.AddToScheme(scheme))
	require.NoError(t, corev1.AddToScheme(scheme))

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
			Labels: map[string]string{
				"secretfactory.io/managed":         "true",
				"secretfactory.io/claim-name":      "rotation-test",
				"secretfactory.io/claim-namespace": "default",
			},
			Annotations: map[string]string{"secretfactory.io/controller-version": "v1alpha1"},
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{
			"password": []byte("old-password"),
		},
	}
	require.NoError(t, controllerutil.SetControllerReference(claim, existingSecret, scheme))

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
		Client:   fakeClient,
		Scheme:   scheme,
		Recorder: mockRecorder,
		Config:   &config.Config{},
	}

	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "rotation-test", Namespace: "default"},
	})

	require.NoError(t, err)
	require.Greater(t, result.RequeueAfter, time.Duration(0))

	updatedClaim := &secretfactoryv1alpha1.SecretClaim{}
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "rotation-test", Namespace: "default"}, updatedClaim))
	require.EqualValues(t, 1, updatedClaim.Status.Rotation.RotationCount)
}

func TestReconcileWithManualTrigger(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, secretfactoryv1alpha1.AddToScheme(scheme))
	require.NoError(t, corev1.AddToScheme(scheme))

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
			Labels: map[string]string{
				"secretfactory.io/managed":         "true",
				"secretfactory.io/claim-name":      "rotation-test",
				"secretfactory.io/claim-namespace": "default",
			},
			Annotations: map[string]string{"secretfactory.io/controller-version": "v1alpha1"},
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{
			"password": []byte("current-password"),
		},
	}
	require.NoError(t, controllerutil.SetControllerReference(claim, existingSecret, scheme))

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
		Client:   fakeClient,
		Scheme:   scheme,
		Recorder: mockRecorder,
		Config:   &config.Config{},
	}

	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "rotation-test", Namespace: "default"},
	})

	require.NoError(t, err)
	require.Greater(t, result.RequeueAfter, time.Duration(0))

	updatedClaim := &secretfactoryv1alpha1.SecretClaim{}
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "rotation-test", Namespace: "default"}, updatedClaim))

	// Should have incremented rotation count despite not being due
	require.EqualValues(t, 1, updatedClaim.Status.Rotation.RotationCount)

	// Annotation should be cleared
	_, ok := updatedClaim.Annotations["secretfactory.io/rotate"]
	require.False(t, ok, "expected rotation trigger annotation to be cleared")
}

func TestReconcileNoRotationBackwardCompat(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, secretfactoryv1alpha1.AddToScheme(scheme))
	require.NoError(t, corev1.AddToScheme(scheme))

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
			Labels: map[string]string{
				"secretfactory.io/managed":         "true",
				"secretfactory.io/claim-name":      "no-rotation-test",
				"secretfactory.io/claim-namespace": "default",
			},
			Annotations: map[string]string{"secretfactory.io/controller-version": "v1alpha1"},
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{
			"password": []byte("some-password"),
		},
	}
	require.NoError(t, controllerutil.SetControllerReference(claim, existingSecret, scheme))

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(&secretfactoryv1alpha1.SecretClaim{}).
		WithObjects(claim, existingSecret).
		Build()

	mockRecorder := &record.FakeRecorder{Events: make(chan string, 100)}
	r := &SecretClaimReconciler{
		Client:   fakeClient,
		Scheme:   scheme,
		Recorder: mockRecorder,
		Config:   &config.Config{},
	}

	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "no-rotation-test", Namespace: "default"},
	})

	require.NoError(t, err)
	require.Equal(t, time.Duration(0), result.RequeueAfter, "expected no requeue for non-rotated claim")

	updatedClaim := &secretfactoryv1alpha1.SecretClaim{}
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "no-rotation-test", Namespace: "default"}, updatedClaim))
	require.NotNil(t, updatedClaim.Status.SecretRef)
	require.Equal(t, "no-rotation-test", updatedClaim.Status.SecretRef.Name)
}
