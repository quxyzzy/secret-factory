package controller

import (
	"context"
	"fmt"

	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
	"github.com/quxyzzy/secret-factory/internal/generator"
)

// GenerateSecretData processes all keys in a SecretClaim and generates a complete data map.
// It returns an error if any generator fails or if template cycles are detected.
// All keys are generated atomically - if any fail, none are created.
// When existingData is non-nil, random and password generators reuse existing values
// instead of generating new ones (to prevent reconcile loops in Always mode).
func GenerateSecretData(ctx context.Context, k8sClient client.Client, scheme *runtime.Scheme, claim *secretfactoryv1alpha1.SecretClaim, allowedCopyNamespaces []string, existingData ...map[string][]byte) (map[string][]byte, error) {
	var existing map[string][]byte
	if len(existingData) > 0 {
		existing = existingData[0]
	}
	// Check for duplicate key names
	seen := make(map[string]bool, len(claim.Spec.Keys))
	for _, key := range claim.Spec.Keys {
		if seen[key.Name] {
			return nil, fmt.Errorf("duplicate key name: %q", key.Name)
		}
		seen[key.Name] = true

		// Validate generator or secretClass is set (but not both)
		if key.Generator == nil && key.SecretClass == nil {
			return nil, fmt.Errorf("key %q: must specify either generator or secretClass", key.Name)
		}
		if key.Generator != nil && key.SecretClass != nil {
			return nil, fmt.Errorf("key %q: cannot specify both generator and secretClass", key.Name)
		}
	}

	// First, detect template cycles
	if err := generator.DetectTemplateCycle(claim.Spec.Keys); err != nil {
		return nil, fmt.Errorf("template cycle detected: %w", err)
	}

	// Topologically sort keys so dependencies are processed before dependents
	keys, err := generator.TopologicalSort(claim.Spec.Keys)
	if err != nil {
		return nil, fmt.Errorf("failed to sort keys: %w", err)
	}

	// Generate all key values
	data := make(map[string][]byte)
	templateContext := make(map[string]string)

	reconciler := &SecretClaimReconciler{
		Client: k8sClient,
		Scheme: scheme,
	}

	for _, keySpec := range keys {
		// For non-deterministic generators (random, password), reuse existing
		// values when available to prevent reconcile loops in Always mode.
		if existing != nil && keySpec.Generator != nil &&
			(keySpec.Generator.Random != nil || keySpec.Generator.Password != nil) {
			if val, ok := existing[keySpec.Name]; ok && len(val) > 0 {
				data[keySpec.Name] = val
				templateContext[keySpec.Name] = string(val)
				continue
			}
		}

		value, err := reconciler.generateKeyValue(ctx, &keySpec, claim, allowedCopyNamespaces, templateContext)
		if err != nil {
			return nil, fmt.Errorf("failed to generate key %q: %w", keySpec.Name, err)
		}

		data[keySpec.Name] = []byte(value)
		templateContext[keySpec.Name] = value
	}

	return data, nil
}

// resolveGenerator returns the GeneratorConfig for a KeySpec
// Either from inline generator or by resolving SecretClass reference
func (r *SecretClaimReconciler) resolveGenerator(
	ctx context.Context,
	key *secretfactoryv1alpha1.KeySpec,
	claimNamespace string,
) (*secretfactoryv1alpha1.GeneratorConfig, error) {
	// Validate exactly one is set
	if key.Generator == nil && key.SecretClass == nil {
		return nil, fmt.Errorf("key %q has neither generator nor secretClass", key.Name)
	}
	if key.Generator != nil && key.SecretClass != nil {
		return nil, fmt.Errorf("key %q has both generator and secretClass (mutually exclusive)", key.Name)
	}

	// Inline generator - return directly
	if key.Generator != nil {
		return key.Generator, nil
	}

	// SecretClass reference - resolve it
	namespace := key.SecretClass.Namespace
	if namespace == "" {
		namespace = claimNamespace
	}

	var secretClass secretfactoryv1alpha1.SecretClass
	if err := r.Get(ctx, client.ObjectKey{
		Name:      key.SecretClass.Name,
		Namespace: namespace,
	}, &secretClass); err != nil {
		return nil, fmt.Errorf("failed to get SecretClass %s/%s: %w", namespace, key.SecretClass.Name, err)
	}

	// Return a copy of the generator config to avoid aliasing into the cached object
	genCopy := secretClass.Spec.Generator
	return &genCopy, nil
}

// generateKeyValue generates a single key value based on its generator configuration
func (r *SecretClaimReconciler) generateKeyValue(
	ctx context.Context,
	keySpec *secretfactoryv1alpha1.KeySpec,
	claim *secretfactoryv1alpha1.SecretClaim,
	allowedCopyNamespaces []string,
	templateContext map[string]string,
) (string, error) {
	// Resolve generator (inline or from SecretClass)
	gen, err := r.resolveGenerator(ctx, keySpec, claim.Namespace)
	if err != nil {
		return "", err
	}

	// Exactly one generator type must be set
	setCount := 0
	if gen.Random != nil {
		setCount++
	}
	if gen.Password != nil {
		setCount++
	}
	if gen.Template != nil {
		setCount++
	}
	if gen.Copy != nil {
		setCount++
	}

	if setCount == 0 {
		return "", fmt.Errorf("no generator specified")
	}
	if setCount > 1 {
		return "", fmt.Errorf("multiple generators specified (only one allowed)")
	}

	// Call the appropriate generator
	if gen.Random != nil {
		val, err := generator.GenerateRandom(gen.Random)
		if err != nil {
			generatorErrors.WithLabelValues("random").Inc()
			return "", err
		}
		return val, nil
	}

	if gen.Password != nil {
		val, err := generator.GeneratePassword(gen.Password)
		if err != nil {
			generatorErrors.WithLabelValues("password").Inc()
			return "", err
		}
		return val, nil
	}

	if gen.Template != nil {
		val, err := generator.GenerateTemplate(gen.Template.Template, templateContext)
		if err != nil {
			generatorErrors.WithLabelValues("template").Inc()
			return "", err
		}
		return val, nil
	}

	if gen.Copy != nil {
		val, err := generator.GenerateCopy(ctx, r.Client, gen.Copy, allowedCopyNamespaces, claim.Namespace)
		if err != nil {
			generatorErrors.WithLabelValues("copy").Inc()
			return "", err
		}
		return val, nil
	}

	return "", fmt.Errorf("no valid generator found")
}
