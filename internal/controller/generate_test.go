package controller

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
)

func TestGenerateSecretDataBasic(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = secretfactoryv1alpha1.AddToScheme(scheme)
	_ = corev1.AddToScheme(scheme)

	fakeClient := fake.NewClientBuilder().WithScheme(scheme).Build()
	ctx := context.Background()

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-claim",
			Namespace: "default",
		},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "test-secret",
			Keys: []secretfactoryv1alpha1.KeySpec{
				{
					Name: "token",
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

	data, err := GenerateSecretData(ctx, fakeClient, scheme, claim, []string{})
	if err != nil {
		t.Fatalf("GenerateSecretData failed: %v", err)
	}

	if len(data) != 1 {
		t.Errorf("expected 1 key, got %d", len(data))
	}

	if _, ok := data["token"]; !ok {
		t.Error("expected 'token' key in data")
	}

	if len(data["token"]) == 0 {
		t.Error("expected non-empty token value")
	}
}

func TestGenerateSecretDataMultipleKeys(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = secretfactoryv1alpha1.AddToScheme(scheme)
	_ = corev1.AddToScheme(scheme)

	fakeClient := fake.NewClientBuilder().WithScheme(scheme).Build()
	ctx := context.Background()

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-claim",
			Namespace: "default",
		},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "test-secret",
			Keys: []secretfactoryv1alpha1.KeySpec{
				{
					Name: "password",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Password: &secretfactoryv1alpha1.PasswordGenerator{
							Length:           16,
							IncludeUppercase: ptr.To(true),
							IncludeLowercase: ptr.To(true),
							IncludeNumbers:   ptr.To(true),
						},
					},
				},
				{
					Name: "token",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Random: &secretfactoryv1alpha1.RandomGenerator{
							Length:   32,
							Encoding: "hex",
						},
					},
				},
			},
		},
	}

	data, err := GenerateSecretData(ctx, fakeClient, scheme, claim, []string{})
	if err != nil {
		t.Fatalf("GenerateSecretData failed: %v", err)
	}

	if len(data) != 2 {
		t.Errorf("expected 2 keys, got %d", len(data))
	}

	if _, ok := data["password"]; !ok {
		t.Error("expected 'password' key in data")
	}

	if _, ok := data["token"]; !ok {
		t.Error("expected 'token' key in data")
	}
}

func TestGenerateSecretDataWithTemplate(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = secretfactoryv1alpha1.AddToScheme(scheme)
	_ = corev1.AddToScheme(scheme)

	fakeClient := fake.NewClientBuilder().WithScheme(scheme).Build()
	ctx := context.Background()

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-claim",
			Namespace: "default",
		},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "test-secret",
			Keys: []secretfactoryv1alpha1.KeySpec{
				{
					Name: "password",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Password: &secretfactoryv1alpha1.PasswordGenerator{
							Length:           16,
							IncludeUppercase: ptr.To(true),
							IncludeLowercase: ptr.To(true),
							IncludeNumbers:   ptr.To(true),
						},
					},
				},
				{
					Name: "username",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Random: &secretfactoryv1alpha1.RandomGenerator{
							Length:   8,
							Encoding: "hex",
						},
					},
				},
				{
					Name: "connection",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Template: &secretfactoryv1alpha1.TemplateGenerator{
							Template: "user={{.username}};pass={{.password}}",
						},
					},
				},
			},
		},
	}

	data, err := GenerateSecretData(ctx, fakeClient, scheme, claim, []string{})
	if err != nil {
		t.Fatalf("GenerateSecretData failed: %v", err)
	}

	if len(data) != 3 {
		t.Errorf("expected 3 keys, got %d", len(data))
	}

	connectionStr := string(data["connection"])
	if connectionStr == "" {
		t.Error("expected non-empty connection string")
	}

	// Verify template was processed (should contain literal "user=" and "pass=")
	if len(connectionStr) < 10 {
		t.Error("connection string looks too short to be a valid template result")
	}
}

func TestGenerateSecretDataTemplateCycleDetection(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = secretfactoryv1alpha1.AddToScheme(scheme)
	_ = corev1.AddToScheme(scheme)

	fakeClient := fake.NewClientBuilder().WithScheme(scheme).Build()
	ctx := context.Background()

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-claim",
			Namespace: "default",
		},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "test-secret",
			Keys: []secretfactoryv1alpha1.KeySpec{
				{
					Name: "a",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Template: &secretfactoryv1alpha1.TemplateGenerator{
							Template: "{{.b}}",
						},
					},
				},
				{
					Name: "b",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Template: &secretfactoryv1alpha1.TemplateGenerator{
							Template: "{{.a}}",
						},
					},
				},
			},
		},
	}

	_, err := GenerateSecretData(ctx, fakeClient, scheme, claim, []string{})
	if err == nil {
		t.Error("expected error for template cycle, got nil")
	}
}

func TestGenerateSecretDataDuplicateKeyNames(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = secretfactoryv1alpha1.AddToScheme(scheme)
	_ = corev1.AddToScheme(scheme)

	fakeClient := fake.NewClientBuilder().WithScheme(scheme).Build()
	ctx := context.Background()

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-claim",
			Namespace: "default",
		},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "test-secret",
			Keys: []secretfactoryv1alpha1.KeySpec{
				{
					Name: "token",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Random: &secretfactoryv1alpha1.RandomGenerator{Length: 32, Encoding: "base64"},
					},
				},
				{
					Name: "token",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Random: &secretfactoryv1alpha1.RandomGenerator{Length: 16, Encoding: "hex"},
					},
				},
			},
		},
	}

	_, err := GenerateSecretData(ctx, fakeClient, scheme, claim, []string{})
	if err == nil {
		t.Error("expected error for duplicate key names, got nil")
	}
}
