package controller

import (
	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
)

// NormalizeClaim applies defaults and normalizes the SecretClaim spec before processing.
// This ensures all optional fields have sensible defaults applied consistently.
func NormalizeClaim(claim *secretfactoryv1alpha1.SecretClaim) {
	if claim == nil {
		return
	}

	// Set default secretType to Opaque if not specified
	if claim.Spec.SecretType == "" {
		claim.Spec.SecretType = corev1.SecretTypeOpaque
	}

	// Set default policy createMode to IfNotExists if not specified
	if claim.Spec.Policy.CreateMode == "" {
		claim.Spec.Policy.CreateMode = "IfNotExists"
	}

	// Set default immutable to false if not specified
	if claim.Spec.Immutable == nil {
		immutableFalse := false
		claim.Spec.Immutable = &immutableFalse
	}

	// Apply defaults to each key's generator configuration
	for i := range claim.Spec.Keys {
		normalizeGenerator(claim.Spec.Keys[i].Generator)
	}
}

// normalizeGenerator applies defaults to a GeneratorConfig.
func normalizeGenerator(gen *secretfactoryv1alpha1.GeneratorConfig) {
	if gen == nil {
		return
	}

	// Apply password generator defaults
	if gen.Password != nil {
		normalizePasswordGenerator(gen.Password)
	}

	// Apply random generator defaults
	if gen.Random != nil {
		normalizeRandomGenerator(gen.Random)
	}
}

// normalizePasswordGenerator applies defaults to a PasswordGenerator.
func normalizePasswordGenerator(pwd *secretfactoryv1alpha1.PasswordGenerator) {
	if pwd == nil {
		return
	}

	// Set default for includeUppercase to true if not specified
	if pwd.IncludeUppercase == nil {
		includeUppercaseTrue := true
		pwd.IncludeUppercase = &includeUppercaseTrue
	}

	// Set default for includeLowercase to true if not specified
	if pwd.IncludeLowercase == nil {
		includeLowercaseTrue := true
		pwd.IncludeLowercase = &includeLowercaseTrue
	}

	// Set default for includeNumbers to true if not specified
	if pwd.IncludeNumbers == nil {
		includeNumbersTrue := true
		pwd.IncludeNumbers = &includeNumbersTrue
	}

	// Set default for includeSymbols to false if not specified
	if pwd.IncludeSymbols == nil {
		includeSymbolsFalse := false
		pwd.IncludeSymbols = &includeSymbolsFalse
	}
}

// normalizeRandomGenerator applies defaults to a RandomGenerator.
func normalizeRandomGenerator(rand *secretfactoryv1alpha1.RandomGenerator) {
	if rand == nil {
		return
	}

	// Set default encoding to base64 if not specified
	if rand.Encoding == "" {
		rand.Encoding = "base64"
	}
}
