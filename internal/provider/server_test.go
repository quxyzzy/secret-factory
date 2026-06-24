package provider

import (
	"context"
	"encoding/json"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	pb "sigs.k8s.io/secrets-store-csi-driver/provider/v1alpha1"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
)

func TestMountAuthorized(t *testing.T) {
	scheme := runtime.NewScheme()
	secretfactoryv1alpha1.AddToScheme(scheme)
	corev1.AddToScheme(scheme)

	binding := &secretfactoryv1alpha1.SecretBinding{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-binding",
			Namespace: "secretfactory-system",
		},
		Spec: secretfactoryv1alpha1.SecretBindingSpec{
			SecretRef: secretfactoryv1alpha1.SecretBindingSecretRef{
				Name: "test-secret",
			},
			AccessPolicy: secretfactoryv1alpha1.AccessPolicy{
				AllowedSPIFFEIDs: []string{
					"spiffe://spiffe.cilium/ns/myapp/sa/myapp",
				},
			},
		},
	}

	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-secret",
			Namespace: "secretfactory-system",
		},
		Data: map[string][]byte{
			"password": []byte("test-password"),
			"username": []byte("admin"),
		},
	}

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(binding, secret).
		Build()

	provider := &SecretFactoryProvider{
		Client:      fakeClient,
		TrustDomain: "spiffe.cilium",
	}

	attrs, _ := json.Marshal(map[string]string{
		"secretBinding":                          "secretfactory-system/test-binding",
		"csi.storage.k8s.io/pod.namespace":       "myapp",
		"csi.storage.k8s.io/serviceAccount.name": "myapp",
	})

	req := &pb.MountRequest{
		Attributes: string(attrs),
	}

	resp, err := provider.Mount(context.Background(), req)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	if resp.Error != nil {
		t.Errorf("expected success, got error: %v", resp.Error)
	}

	if len(resp.Files) != 2 {
		t.Errorf("expected 2 files, got %d", len(resp.Files))
	}

	// Check file permissions
	for _, file := range resp.Files {
		if file.Mode != 0400 {
			t.Errorf("expected file mode 0400, got %o", file.Mode)
		}
	}
}

func TestMountAuthorizedCustomFileMode(t *testing.T) {
	scheme := runtime.NewScheme()
	secretfactoryv1alpha1.AddToScheme(scheme)
	corev1.AddToScheme(scheme)

	binding := &secretfactoryv1alpha1.SecretBinding{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-binding",
			Namespace: "secretfactory-system",
		},
		Spec: secretfactoryv1alpha1.SecretBindingSpec{
			SecretRef: secretfactoryv1alpha1.SecretBindingSecretRef{
				Name: "test-secret",
			},
			AccessPolicy: secretfactoryv1alpha1.AccessPolicy{
				AllowedSPIFFEIDs: []string{
					"spiffe://spiffe.cilium/ns/myapp/sa/myapp",
				},
			},
		},
	}

	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-secret",
			Namespace: "secretfactory-system",
		},
		Data: map[string][]byte{
			"password": []byte("test-password"),
		},
	}

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(binding, secret).
		Build()

	provider := &SecretFactoryProvider{
		Client:      fakeClient,
		TrustDomain: "spiffe.cilium",
		FileMode:    0440,
	}

	attrs, _ := json.Marshal(map[string]string{
		"secretBinding":                          "secretfactory-system/test-binding",
		"csi.storage.k8s.io/pod.namespace":       "myapp",
		"csi.storage.k8s.io/serviceAccount.name": "myapp",
	})

	req := &pb.MountRequest{
		Attributes: string(attrs),
	}

	resp, err := provider.Mount(context.Background(), req)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if resp.Error != nil {
		t.Errorf("expected success, got error: %v", resp.Error)
	}
	if len(resp.Files) != 1 {
		t.Errorf("expected 1 file, got %d", len(resp.Files))
	}
	if resp.Files[0].Mode != 0440 {
		t.Errorf("expected file mode 0440, got %o", resp.Files[0].Mode)
	}
}

func TestMountDenied(t *testing.T) {
	scheme := runtime.NewScheme()
	secretfactoryv1alpha1.AddToScheme(scheme)
	corev1.AddToScheme(scheme)

	binding := &secretfactoryv1alpha1.SecretBinding{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-binding",
			Namespace: "secretfactory-system",
		},
		Spec: secretfactoryv1alpha1.SecretBindingSpec{
			SecretRef: secretfactoryv1alpha1.SecretBindingSecretRef{
				Name: "test-secret",
			},
			AccessPolicy: secretfactoryv1alpha1.AccessPolicy{
				AllowedSPIFFEIDs: []string{
					"spiffe://spiffe.cilium/ns/myapp/sa/myapp",
				},
			},
		},
	}

	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-secret",
			Namespace: "secretfactory-system",
		},
		Data: map[string][]byte{
			"password": []byte("test-password"),
		},
	}

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(binding, secret).
		Build()

	provider := &SecretFactoryProvider{
		Client:      fakeClient,
		TrustDomain: "spiffe.cilium",
	}

	attrs, _ := json.Marshal(map[string]string{
		"secretBinding":                          "secretfactory-system/test-binding",
		"csi.storage.k8s.io/pod.namespace":       "default", // wrong namespace
		"csi.storage.k8s.io/serviceAccount.name": "attacker",
	})

	req := &pb.MountRequest{
		Attributes: string(attrs),
	}

	resp, err := provider.Mount(context.Background(), req)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	if resp.Error == nil {
		t.Errorf("expected PermissionDenied error")
	}

	if resp.Error.Code != "PermissionDenied" {
		t.Errorf("expected PermissionDenied, got %s", resp.Error.Code)
	}
}

func TestMountKeyFiltering(t *testing.T) {
	scheme := runtime.NewScheme()
	secretfactoryv1alpha1.AddToScheme(scheme)
	corev1.AddToScheme(scheme)

	binding := &secretfactoryv1alpha1.SecretBinding{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-binding",
			Namespace: "secretfactory-system",
		},
		Spec: secretfactoryv1alpha1.SecretBindingSpec{
			SecretRef: secretfactoryv1alpha1.SecretBindingSecretRef{
				Name: "test-secret",
				Keys: []string{"password"}, // only expose password key
			},
			AccessPolicy: secretfactoryv1alpha1.AccessPolicy{
				AllowedSPIFFEIDs: []string{
					"spiffe://spiffe.cilium/ns/myapp/sa/myapp",
				},
			},
		},
	}

	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-secret",
			Namespace: "secretfactory-system",
		},
		Data: map[string][]byte{
			"password": []byte("test-password"),
			"username": []byte("admin"),
			"api-key":  []byte("secret-key"),
		},
	}

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(binding, secret).
		Build()

	provider := &SecretFactoryProvider{
		Client:      fakeClient,
		TrustDomain: "spiffe.cilium",
	}

	attrs, _ := json.Marshal(map[string]string{
		"secretBinding":                          "secretfactory-system/test-binding",
		"csi.storage.k8s.io/pod.namespace":       "myapp",
		"csi.storage.k8s.io/serviceAccount.name": "myapp",
	})

	req := &pb.MountRequest{
		Attributes: string(attrs),
	}

	resp, err := provider.Mount(context.Background(), req)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	if len(resp.Files) != 1 {
		t.Errorf("expected 1 file (only password), got %d", len(resp.Files))
	}

	if resp.Files[0].Path != "password" {
		t.Errorf("expected 'password' file, got %s", resp.Files[0].Path)
	}
}

func TestMountMissingBinding(t *testing.T) {
	scheme := runtime.NewScheme()
	secretfactoryv1alpha1.AddToScheme(scheme)
	corev1.AddToScheme(scheme)

	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-secret",
			Namespace: "secretfactory-system",
		},
		Data: map[string][]byte{
			"password": []byte("test-password"),
		},
	}

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(secret).
		Build()

	provider := &SecretFactoryProvider{
		Client:      fakeClient,
		TrustDomain: "spiffe.cilium",
	}

	attrs, _ := json.Marshal(map[string]string{
		"secretBinding":                          "secretfactory-system/nonexistent-binding",
		"csi.storage.k8s.io/pod.namespace":       "myapp",
		"csi.storage.k8s.io/serviceAccount.name": "myapp",
	})

	req := &pb.MountRequest{
		Attributes: string(attrs),
	}

	_, err := provider.Mount(context.Background(), req)
	if err == nil {
		t.Errorf("expected error for missing binding")
	}
}

func TestMountMissingSecret(t *testing.T) {
	scheme := runtime.NewScheme()
	secretfactoryv1alpha1.AddToScheme(scheme)
	corev1.AddToScheme(scheme)

	binding := &secretfactoryv1alpha1.SecretBinding{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-binding",
			Namespace: "secretfactory-system",
		},
		Spec: secretfactoryv1alpha1.SecretBindingSpec{
			SecretRef: secretfactoryv1alpha1.SecretBindingSecretRef{
				Name: "nonexistent-secret",
			},
			AccessPolicy: secretfactoryv1alpha1.AccessPolicy{
				AllowedSPIFFEIDs: []string{
					"spiffe://spiffe.cilium/ns/myapp/sa/myapp",
				},
			},
		},
	}

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(binding).
		Build()

	provider := &SecretFactoryProvider{
		Client:      fakeClient,
		TrustDomain: "spiffe.cilium",
	}

	attrs, _ := json.Marshal(map[string]string{
		"secretBinding":                          "secretfactory-system/test-binding",
		"csi.storage.k8s.io/pod.namespace":       "myapp",
		"csi.storage.k8s.io/serviceAccount.name": "myapp",
	})

	req := &pb.MountRequest{
		Attributes: string(attrs),
	}

	_, err := provider.Mount(context.Background(), req)
	if err == nil {
		t.Errorf("expected error for missing secret")
	}
}

func TestVersion(t *testing.T) {
	provider := &SecretFactoryProvider{
		TrustDomain: "spiffe.cilium",
	}

	req := &pb.VersionRequest{
		Version: "v1alpha1",
	}

	resp, err := provider.Version(context.Background(), req)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	if resp.RuntimeName != "secretfactory" {
		t.Errorf("expected RuntimeName='secretfactory', got %q", resp.RuntimeName)
	}

	if resp.Version != "v1alpha1" {
		t.Errorf("expected Version='v1alpha1', got %q", resp.Version)
	}
}
