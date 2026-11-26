package generator

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
)

// GenerateCopy fetches a value from another secret based on the CopyGenerator spec.
// Access is enforced in two layers: operator policy (deps.Policy.CopyAllowed) is the
// source of truth and is always checked; the claim's own allowCopyFrom list can only
// narrow further, never widen access the policy didn't already grant (S-C1).
func GenerateCopy(ctx context.Context, deps Deps, spec *secretfactoryv1alpha1.CopyGenerator) (string, error) {
	if !deps.Policy.CopyAllowed(deps.Namespace, spec.Namespace) {
		return "", fmt.Errorf("%w: copy from namespace %q not allowed by policy", ErrPolicyDenied, spec.Namespace)
	}
	if len(deps.AllowCopyFrom) > 0 && spec.Namespace != deps.Namespace {
		narrowed := false
		for _, ns := range deps.AllowCopyFrom {
			if ns == spec.Namespace {
				narrowed = true
				break
			}
		}
		if !narrowed {
			return "", fmt.Errorf("%w: copy from namespace %q not in claim's allowCopyFrom", ErrPolicyDenied, spec.Namespace)
		}
	}

	sourceSecret := &corev1.Secret{}
	namespacedName := types.NamespacedName{
		Namespace: spec.Namespace,
		Name:      spec.Name,
	}
	if err := deps.Reader.Get(ctx, namespacedName, sourceSecret); err != nil {
		if apierrors.IsNotFound(err) {
			return "", fmt.Errorf("%w: secret %q not found in namespace %q", ErrSourceUnavailable, spec.Name, spec.Namespace)
		}
		return "", fmt.Errorf("%w: fetch secret %q in namespace %q: %v", ErrSourceUnavailable, spec.Name, spec.Namespace, err)
	}

	value, exists := sourceSecret.Data[spec.Key]
	if !exists {
		return "", fmt.Errorf("%w: key %q not found in secret %q (namespace %q)", ErrSourceUnavailable, spec.Key, spec.Name, spec.Namespace)
	}
	if len(value) == 0 {
		return "", fmt.Errorf("%w: value for key %q in secret %q (namespace %q) is empty", ErrSourceUnavailable, spec.Key, spec.Name, spec.Namespace)
	}

	return string(value), nil
}
