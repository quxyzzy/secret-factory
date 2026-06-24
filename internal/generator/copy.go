package generator

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
)

// GenerateCopy fetches a value from another secret based on the CopyGenerator spec.
// It enforces namespace policy: same namespace is always allowed, cross-namespace
// requires the source namespace to be in allowedNamespaces.
func GenerateCopy(
	ctx context.Context,
	k8sClient client.Client,
	spec *secretfactoryv1alpha1.CopyGenerator,
	allowedNamespaces []string,
	currentNamespace string,
) (string, error) {
	// Validate namespace access
	if spec.Namespace != currentNamespace {
		// Cross-namespace copy requires explicit allowlist
		allowed := false
		for _, ns := range allowedNamespaces {
			if ns == spec.Namespace {
				allowed = true
				break
			}
		}
		if !allowed {
			return "", fmt.Errorf("namespace %q is not allowed for copy (current namespace: %q, allowed: %v)",
				spec.Namespace, currentNamespace, allowedNamespaces)
		}
	}

	// Fetch the source secret
	sourceSecret := &corev1.Secret{}
	namespacedName := types.NamespacedName{
		Namespace: spec.Namespace,
		Name:      spec.Name,
	}
	if err := k8sClient.Get(ctx, namespacedName, sourceSecret); err != nil {
		if apierrors.IsNotFound(err) {
			return "", fmt.Errorf("secret %q not found in namespace %q", spec.Name, spec.Namespace)
		}
		return "", fmt.Errorf("failed to fetch secret %q from namespace %q: %w", spec.Name, spec.Namespace, err)
	}

	// Get the value from the secret data
	value, exists := sourceSecret.Data[spec.Key]
	if !exists {
		return "", fmt.Errorf("key %q not found in secret %q (namespace %q)", spec.Key, spec.Name, spec.Namespace)
	}

	// Check for empty value
	if len(value) == 0 {
		return "", fmt.Errorf("value for key %q in secret %q (namespace %q) is empty", spec.Key, spec.Name, spec.Namespace)
	}

	return string(value), nil
}
