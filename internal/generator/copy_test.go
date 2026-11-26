package generator

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
	"github.com/quxyzzy/secret-factory/internal/config"
	"github.com/stretchr/testify/require"
)

func newCopyTestScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	require.NoError(t, secretfactoryv1alpha1.AddToScheme(scheme))
	return scheme
}

func TestGenerateCopy_SameNamespace(t *testing.T) {
	ctx := context.Background()
	namespace := "default"

	sourceSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "source-secret-same-ns", Namespace: namespace},
		Data:       map[string][]byte{"password": []byte("secret-password")},
	}

	c := fake.NewClientBuilder().WithScheme(newCopyTestScheme(t)).WithObjects(sourceSecret).Build()

	spec := &secretfactoryv1alpha1.CopyGenerator{Namespace: namespace, Name: "source-secret-same-ns", Key: "password"}
	deps := Deps{Reader: c, Policy: &config.Policy{}, Namespace: namespace}

	result, err := GenerateCopy(ctx, deps, spec)
	require.NoError(t, err)
	require.Equal(t, "secret-password", result)
}

func TestGenerateCopy_AllowedByConfigPolicy(t *testing.T) {
	ctx := context.Background()
	currentNamespace := "default"
	sourceNamespace := "allowed-ns-1"

	sourceSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "source-secret-allowed", Namespace: sourceNamespace},
		Data:       map[string][]byte{"token": []byte("my-token-value")},
	}

	c := fake.NewClientBuilder().WithScheme(newCopyTestScheme(t)).WithObjects(sourceSecret).Build()

	spec := &secretfactoryv1alpha1.CopyGenerator{Namespace: sourceNamespace, Name: "source-secret-allowed", Key: "token"}
	policy := &config.Policy{Copy: config.CopyPolicy{currentNamespace: {sourceNamespace}}}
	deps := Deps{Reader: c, Policy: policy, Namespace: currentNamespace}

	result, err := GenerateCopy(ctx, deps, spec)
	require.NoError(t, err)
	require.Equal(t, "my-token-value", result)
}

func TestGenerateCopy_DeniedByConfigPolicy(t *testing.T) {
	ctx := context.Background()
	currentNamespace := "default"
	sourceNamespace := "denied-ns-1"

	sourceSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "source-secret-denied", Namespace: sourceNamespace},
		Data:       map[string][]byte{"data": []byte("secret")},
	}

	c := fake.NewClientBuilder().WithScheme(newCopyTestScheme(t)).WithObjects(sourceSecret).Build()

	spec := &secretfactoryv1alpha1.CopyGenerator{Namespace: sourceNamespace, Name: "source-secret-denied", Key: "data"}
	// No config policy entry at all for currentNamespace -> denied regardless of claim allowCopyFrom.
	deps := Deps{Reader: c, Policy: &config.Policy{}, Namespace: currentNamespace, AllowCopyFrom: []string{sourceNamespace}}

	result, err := GenerateCopy(ctx, deps, spec)
	require.Error(t, err)
	require.Equal(t, "", result)
	require.ErrorIs(t, err, ErrPolicyDenied)
}

// TestGenerateCopy_ClaimCannotWidenPolicy is the S-C1 attack scenario: a claim
// lists an unauthorized namespace in its own allowCopyFrom, but operator config
// policy never granted it - must still be denied.
func TestGenerateCopy_ClaimCannotWidenPolicy(t *testing.T) {
	ctx := context.Background()
	deps := Deps{
		Reader:        fake.NewClientBuilder().WithScheme(newCopyTestScheme(t)).Build(),
		Policy:        &config.Policy{}, // no copy policy configured anywhere
		Namespace:     "default",
		AllowCopyFrom: []string{"secret-ns"},
	}
	spec := &secretfactoryv1alpha1.CopyGenerator{Namespace: "secret-ns", Name: "whatever", Key: "k"}

	_, err := GenerateCopy(ctx, deps, spec)
	require.Error(t, err)
	require.ErrorIs(t, err, ErrPolicyDenied)
}

func TestGenerateCopy_ClaimNarrowsAllowedPolicy(t *testing.T) {
	ctx := context.Background()
	currentNamespace := "default"
	sourceNamespace := "allowed-ns-1"

	// Config policy allows the copy, but claim's own allowCopyFrom doesn't list it.
	policy := &config.Policy{Copy: config.CopyPolicy{currentNamespace: {sourceNamespace}}}
	deps := Deps{
		Reader:        fake.NewClientBuilder().WithScheme(newCopyTestScheme(t)).Build(),
		Policy:        policy,
		Namespace:     currentNamespace,
		AllowCopyFrom: []string{"some-other-ns"},
	}
	spec := &secretfactoryv1alpha1.CopyGenerator{Namespace: sourceNamespace, Name: "whatever", Key: "k"}

	_, err := GenerateCopy(ctx, deps, spec)
	require.Error(t, err)
	require.ErrorIs(t, err, ErrPolicyDenied)
}

func TestGenerateCopy_SecretNotFound(t *testing.T) {
	ctx := context.Background()
	namespace := "default"

	c := fake.NewClientBuilder().WithScheme(newCopyTestScheme(t)).Build()
	spec := &secretfactoryv1alpha1.CopyGenerator{Namespace: namespace, Name: "nonexistent-secret", Key: "password"}
	deps := Deps{Reader: c, Policy: &config.Policy{}, Namespace: namespace}

	result, err := GenerateCopy(ctx, deps, spec)
	require.Error(t, err)
	require.Equal(t, "", result)
	require.ErrorIs(t, err, ErrSourceUnavailable)
}

func TestGenerateCopy_KeyNotFound(t *testing.T) {
	ctx := context.Background()
	namespace := "default"

	sourceSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "source-secret-keynotfound", Namespace: namespace},
		Data:       map[string][]byte{"password": []byte("secret-password")},
	}
	c := fake.NewClientBuilder().WithScheme(newCopyTestScheme(t)).WithObjects(sourceSecret).Build()

	spec := &secretfactoryv1alpha1.CopyGenerator{Namespace: namespace, Name: "source-secret-keynotfound", Key: "nonexistent-key"}
	deps := Deps{Reader: c, Policy: &config.Policy{}, Namespace: namespace}

	result, err := GenerateCopy(ctx, deps, spec)
	require.Error(t, err)
	require.Equal(t, "", result)
	require.ErrorIs(t, err, ErrSourceUnavailable)
}

func TestGenerateCopy_EmptyValue(t *testing.T) {
	ctx := context.Background()
	namespace := "default"

	sourceSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "source-secret-empty", Namespace: namespace},
		Data:       map[string][]byte{"password": []byte("")},
	}
	c := fake.NewClientBuilder().WithScheme(newCopyTestScheme(t)).WithObjects(sourceSecret).Build()

	spec := &secretfactoryv1alpha1.CopyGenerator{Namespace: namespace, Name: "source-secret-empty", Key: "password"}
	deps := Deps{Reader: c, Policy: &config.Policy{}, Namespace: namespace}

	result, err := GenerateCopy(ctx, deps, spec)
	require.Error(t, err)
	require.Equal(t, "", result)
	require.ErrorIs(t, err, ErrSourceUnavailable)
}
