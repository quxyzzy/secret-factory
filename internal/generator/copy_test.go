package generator

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
	"github.com/stretchr/testify/require"
)

func TestGenerateCopy_SameNamespace(t *testing.T) {
	ctx := context.Background()
	namespace := "default"

	// Create a source secret with a unique name for this test
	sourceSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "source-secret-same-ns",
			Namespace: namespace,
		},
		Data: map[string][]byte{
			"password": []byte("secret-password"),
		},
	}

	// Setup fake client with scheme and objects
	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	require.NoError(t, secretfactoryv1alpha1.AddToScheme(scheme))
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(sourceSecret).Build()

	// Copy from same namespace (always allowed)
	spec := &secretfactoryv1alpha1.CopyGenerator{
		Namespace: namespace,
		Name:      "source-secret-same-ns",
		Key:       "password",
	}

	result, err := GenerateCopy(ctx, c, spec, []string{}, namespace)
	require.NoError(t, err)
	require.Equal(t, "secret-password", result)
}

func TestGenerateCopy_AllowedNamespace(t *testing.T) {
	ctx := context.Background()
	currentNamespace := "default"
	sourceNamespace := "allowed-ns-1"

	// Create the source namespace
	ns := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name: sourceNamespace,
		},
	}

	// Create a source secret
	sourceSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "source-secret-allowed",
			Namespace: sourceNamespace,
		},
		Data: map[string][]byte{
			"token": []byte("my-token-value"),
		},
	}

	// Setup fake client with scheme and objects
	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	require.NoError(t, secretfactoryv1alpha1.AddToScheme(scheme))
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(ns, sourceSecret).Build()

	// Copy from allowed namespace
	spec := &secretfactoryv1alpha1.CopyGenerator{
		Namespace: sourceNamespace,
		Name:      "source-secret-allowed",
		Key:       "token",
	}

	allowedNamespaces := []string{sourceNamespace}
	result, err := GenerateCopy(ctx, c, spec, allowedNamespaces, currentNamespace)
	require.NoError(t, err)
	require.Equal(t, "my-token-value", result)
}

func TestGenerateCopy_DeniedNamespace(t *testing.T) {
	ctx := context.Background()
	currentNamespace := "default"
	sourceNamespace := "denied-ns-1"

	// Create the source namespace
	ns := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name: sourceNamespace,
		},
	}

	// Create a source secret (even though we won't access it due to policy)
	sourceSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "source-secret-denied",
			Namespace: sourceNamespace,
		},
		Data: map[string][]byte{
			"data": []byte("secret"),
		},
	}

	// Setup fake client with scheme and objects
	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	require.NoError(t, secretfactoryv1alpha1.AddToScheme(scheme))
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(ns, sourceSecret).Build()

	// Try to copy from denied namespace
	spec := &secretfactoryv1alpha1.CopyGenerator{
		Namespace: sourceNamespace,
		Name:      "source-secret-denied",
		Key:       "data",
	}

	// allowedNamespaces doesn't include sourceNamespace
	allowedNamespaces := []string{"allowed-namespace"}
	result, err := GenerateCopy(ctx, c, spec, allowedNamespaces, currentNamespace)
	require.Error(t, err)
	require.Equal(t, "", result)
	require.Contains(t, err.Error(), "not allowed for copy")
}

func TestGenerateCopy_SecretNotFound(t *testing.T) {
	ctx := context.Background()
	namespace := "default"

	// Setup fake client with scheme but no objects
	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	require.NoError(t, secretfactoryv1alpha1.AddToScheme(scheme))
	c := fake.NewClientBuilder().WithScheme(scheme).Build()

	// Don't create any secret
	spec := &secretfactoryv1alpha1.CopyGenerator{
		Namespace: namespace,
		Name:      "nonexistent-secret",
		Key:       "password",
	}

	result, err := GenerateCopy(ctx, c, spec, []string{}, namespace)
	require.Error(t, err)
	require.Equal(t, "", result)
	require.Contains(t, err.Error(), "not found in namespace")
}

func TestGenerateCopy_KeyNotFound(t *testing.T) {
	ctx := context.Background()
	namespace := "default"

	// Create a source secret with a different key
	sourceSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "source-secret-keynotfound",
			Namespace: namespace,
		},
		Data: map[string][]byte{
			"password": []byte("secret-password"),
		},
	}

	// Setup fake client with scheme and objects
	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	require.NoError(t, secretfactoryv1alpha1.AddToScheme(scheme))
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(sourceSecret).Build()

	// Try to copy a non-existent key
	spec := &secretfactoryv1alpha1.CopyGenerator{
		Namespace: namespace,
		Name:      "source-secret-keynotfound",
		Key:       "nonexistent-key",
	}

	result, err := GenerateCopy(ctx, c, spec, []string{}, namespace)
	require.Error(t, err)
	require.Equal(t, "", result)
	require.Contains(t, err.Error(), "key")
	require.Contains(t, err.Error(), "not found")
}

func TestGenerateCopy_EmptyValue(t *testing.T) {
	ctx := context.Background()
	namespace := "default"

	// Create a source secret with an empty value
	sourceSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "source-secret-empty",
			Namespace: namespace,
		},
		Data: map[string][]byte{
			"password": []byte(""),
		},
	}

	// Setup fake client with scheme and objects
	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	require.NoError(t, secretfactoryv1alpha1.AddToScheme(scheme))
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(sourceSecret).Build()

	// Try to copy the empty value
	spec := &secretfactoryv1alpha1.CopyGenerator{
		Namespace: namespace,
		Name:      "source-secret-empty",
		Key:       "password",
	}

	result, err := GenerateCopy(ctx, c, spec, []string{}, namespace)
	require.Error(t, err)
	require.Equal(t, "", result)
	require.Contains(t, err.Error(), "empty")
}
