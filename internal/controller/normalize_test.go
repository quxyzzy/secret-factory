package controller

import (
	"testing"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/utils/ptr"
)

func TestNormalizeClaim_SecretType(t *testing.T) {
	tests := []struct {
		name     string
		input    corev1.SecretType
		expected corev1.SecretType
	}{
		{
			name:     "empty secretType defaults to Opaque",
			input:    "",
			expected: corev1.SecretTypeOpaque,
		},
		{
			name:     "explicit secretType is not overwritten",
			input:    "kubernetes.io/basic-auth",
			expected: "kubernetes.io/basic-auth",
		},
		{
			name:     "Opaque secretType is preserved",
			input:    corev1.SecretTypeOpaque,
			expected: corev1.SecretTypeOpaque,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			claim := &secretfactoryv1alpha1.SecretClaim{
				Spec: secretfactoryv1alpha1.SecretClaimSpec{
					SecretName: "test-secret",
					SecretType: tt.input,
					Keys: []secretfactoryv1alpha1.KeySpec{
						{
							Name: "key1",
							Generator: &secretfactoryv1alpha1.GeneratorConfig{
								Random: &secretfactoryv1alpha1.RandomGenerator{
									Length: 32,
								},
							},
						},
					},
				},
			}

			NormalizeClaim(claim)

			if claim.Spec.SecretType != tt.expected {
				t.Errorf("SecretType: got %q, want %q", claim.Spec.SecretType, tt.expected)
			}
		})
	}
}

func TestNormalizeClaim_PolicyCreateMode(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "empty createMode defaults to IfNotExists",
			input:    "",
			expected: "IfNotExists",
		},
		{
			name:     "explicit createMode is not overwritten",
			input:    "Always",
			expected: "Always",
		},
		{
			name:     "IfNotExists createMode is preserved",
			input:    "IfNotExists",
			expected: "IfNotExists",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			claim := &secretfactoryv1alpha1.SecretClaim{
				Spec: secretfactoryv1alpha1.SecretClaimSpec{
					SecretName: "test-secret",
					Policy: secretfactoryv1alpha1.PolicySpec{
						CreateMode: tt.input,
					},
					Keys: []secretfactoryv1alpha1.KeySpec{
						{
							Name: "key1",
							Generator: &secretfactoryv1alpha1.GeneratorConfig{
								Random: &secretfactoryv1alpha1.RandomGenerator{
									Length: 32,
								},
							},
						},
					},
				},
			}

			NormalizeClaim(claim)

			if claim.Spec.Policy.CreateMode != tt.expected {
				t.Errorf("CreateMode: got %q, want %q", claim.Spec.Policy.CreateMode, tt.expected)
			}
		})
	}
}

func TestNormalizeClaim_Immutable(t *testing.T) {
	tests := []struct {
		name     string
		input    *bool
		expected bool
	}{
		{
			name:     "nil immutable defaults to false",
			input:    nil,
			expected: false,
		},
		{
			name:     "explicit true is not overwritten",
			input:    ptr.To(true),
			expected: true,
		},
		{
			name:     "explicit false is not overwritten",
			input:    ptr.To(false),
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			claim := &secretfactoryv1alpha1.SecretClaim{
				Spec: secretfactoryv1alpha1.SecretClaimSpec{
					SecretName: "test-secret",
					Immutable:  tt.input,
					Keys: []secretfactoryv1alpha1.KeySpec{
						{
							Name: "key1",
							Generator: &secretfactoryv1alpha1.GeneratorConfig{
								Random: &secretfactoryv1alpha1.RandomGenerator{
									Length: 32,
								},
							},
						},
					},
				},
			}

			NormalizeClaim(claim)

			if claim.Spec.Immutable == nil {
				t.Errorf("Immutable: got nil, want pointer to %v", tt.expected)
			} else if *claim.Spec.Immutable != tt.expected {
				t.Errorf("Immutable: got %v, want %v", *claim.Spec.Immutable, tt.expected)
			}
		})
	}
}

func TestNormalizeClaim_PasswordGenerator(t *testing.T) {
	tests := []struct {
		name              string
		inputUppercase    *bool
		inputLowercase    *bool
		inputNumbers      *bool
		inputSymbols      *bool
		expectedUppercase bool
		expectedLowercase bool
		expectedNumbers   bool
		expectedSymbols   bool
	}{
		{
			name:              "all password generator fields default correctly",
			inputUppercase:    nil,
			inputLowercase:    nil,
			inputNumbers:      nil,
			inputSymbols:      nil,
			expectedUppercase: true,
			expectedLowercase: true,
			expectedNumbers:   true,
			expectedSymbols:   false,
		},
		{
			name:              "explicit password generator values are not overwritten",
			inputUppercase:    ptr.To(false),
			inputLowercase:    ptr.To(false),
			inputNumbers:      ptr.To(false),
			inputSymbols:      ptr.To(true),
			expectedUppercase: false,
			expectedLowercase: false,
			expectedNumbers:   false,
			expectedSymbols:   true,
		},
		{
			name:              "partial password generator defaults applied correctly",
			inputUppercase:    ptr.To(true),
			inputLowercase:    nil,
			inputNumbers:      ptr.To(false),
			inputSymbols:      nil,
			expectedUppercase: true,
			expectedLowercase: true,
			expectedNumbers:   false,
			expectedSymbols:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			claim := &secretfactoryv1alpha1.SecretClaim{
				Spec: secretfactoryv1alpha1.SecretClaimSpec{
					SecretName: "test-secret",
					Keys: []secretfactoryv1alpha1.KeySpec{
						{
							Name: "password",
							Generator: &secretfactoryv1alpha1.GeneratorConfig{
								Password: &secretfactoryv1alpha1.PasswordGenerator{
									Length:           16,
									IncludeUppercase: tt.inputUppercase,
									IncludeLowercase: tt.inputLowercase,
									IncludeNumbers:   tt.inputNumbers,
									IncludeSymbols:   tt.inputSymbols,
								},
							},
						},
					},
				},
			}

			NormalizeClaim(claim)

			pwd := claim.Spec.Keys[0].Generator.Password
			if pwd == nil {
				t.Fatalf("Password generator should not be nil after normalization")
			}

			if pwd.IncludeUppercase == nil || *pwd.IncludeUppercase != tt.expectedUppercase {
				t.Errorf("IncludeUppercase: got %v, want %v", ptr.Deref(pwd.IncludeUppercase, false), tt.expectedUppercase)
			}
			if pwd.IncludeLowercase == nil || *pwd.IncludeLowercase != tt.expectedLowercase {
				t.Errorf("IncludeLowercase: got %v, want %v", ptr.Deref(pwd.IncludeLowercase, false), tt.expectedLowercase)
			}
			if pwd.IncludeNumbers == nil || *pwd.IncludeNumbers != tt.expectedNumbers {
				t.Errorf("IncludeNumbers: got %v, want %v", ptr.Deref(pwd.IncludeNumbers, false), tt.expectedNumbers)
			}
			if pwd.IncludeSymbols == nil || *pwd.IncludeSymbols != tt.expectedSymbols {
				t.Errorf("IncludeSymbols: got %v, want %v", ptr.Deref(pwd.IncludeSymbols, false), tt.expectedSymbols)
			}
		})
	}
}

func TestNormalizeClaim_RandomGenerator(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "empty encoding defaults to base64",
			input:    "",
			expected: "base64",
		},
		{
			name:     "explicit hex encoding is not overwritten",
			input:    "hex",
			expected: "hex",
		},
		{
			name:     "explicit raw encoding is not overwritten",
			input:    "raw",
			expected: "raw",
		},
		{
			name:     "explicit base64 encoding is preserved",
			input:    "base64",
			expected: "base64",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			claim := &secretfactoryv1alpha1.SecretClaim{
				Spec: secretfactoryv1alpha1.SecretClaimSpec{
					SecretName: "test-secret",
					Keys: []secretfactoryv1alpha1.KeySpec{
						{
							Name: "key1",
							Generator: &secretfactoryv1alpha1.GeneratorConfig{
								Random: &secretfactoryv1alpha1.RandomGenerator{
									Length:   32,
									Encoding: tt.input,
								},
							},
						},
					},
				},
			}

			NormalizeClaim(claim)

			rand := claim.Spec.Keys[0].Generator.Random
			if rand == nil {
				t.Fatalf("Random generator should not be nil after normalization")
			}

			if rand.Encoding != tt.expected {
				t.Errorf("Encoding: got %q, want %q", rand.Encoding, tt.expected)
			}
		})
	}
}

func TestNormalizeClaim_MultipleKeys(t *testing.T) {
	claim := &secretfactoryv1alpha1.SecretClaim{
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "test-secret",
			Keys: []secretfactoryv1alpha1.KeySpec{
				{
					Name: "password",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Password: &secretfactoryv1alpha1.PasswordGenerator{
							Length:           16,
							IncludeUppercase: nil,
							IncludeLowercase: nil,
						},
					},
				},
				{
					Name: "random-token",
					Generator: &secretfactoryv1alpha1.GeneratorConfig{
						Random: &secretfactoryv1alpha1.RandomGenerator{
							Length:   32,
							Encoding: "",
						},
					},
				},
			},
		},
	}

	NormalizeClaim(claim)

	// Check first key (password generator)
	if claim.Spec.Keys[0].Generator.Password == nil {
		t.Fatalf("First key password generator should not be nil")
	}
	pwd := claim.Spec.Keys[0].Generator.Password
	if pwd.IncludeUppercase == nil || !*pwd.IncludeUppercase {
		t.Errorf("First key IncludeUppercase: got %v, want true", ptr.Deref(pwd.IncludeUppercase, false))
	}
	if pwd.IncludeLowercase == nil || !*pwd.IncludeLowercase {
		t.Errorf("First key IncludeLowercase: got %v, want true", ptr.Deref(pwd.IncludeLowercase, false))
	}

	// Check second key (random generator)
	if claim.Spec.Keys[1].Generator.Random == nil {
		t.Fatalf("Second key random generator should not be nil")
	}
	rand := claim.Spec.Keys[1].Generator.Random
	if rand.Encoding != "base64" {
		t.Errorf("Second key Encoding: got %q, want base64", rand.Encoding)
	}
}

func TestNormalizeClaim_EffectiveSpec(t *testing.T) {
	// Test that normalization produces a complete effective spec
	claim := &secretfactoryv1alpha1.SecretClaim{
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "test-secret",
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
		},
	}

	NormalizeClaim(claim)

	// Verify all defaults are applied
	if claim.Spec.SecretType != corev1.SecretTypeOpaque {
		t.Errorf("SecretType should be Opaque, got %q", claim.Spec.SecretType)
	}
	if claim.Spec.Policy.CreateMode != "IfNotExists" {
		t.Errorf("CreateMode should be IfNotExists, got %q", claim.Spec.Policy.CreateMode)
	}
	if claim.Spec.Immutable == nil || *claim.Spec.Immutable != false {
		t.Errorf("Immutable should be false, got %v", ptr.Deref(claim.Spec.Immutable, false))
	}

	pwd := claim.Spec.Keys[0].Generator.Password
	if pwd.IncludeUppercase == nil || !*pwd.IncludeUppercase {
		t.Errorf("IncludeUppercase should be true, got %v", ptr.Deref(pwd.IncludeUppercase, false))
	}
	if pwd.IncludeLowercase == nil || !*pwd.IncludeLowercase {
		t.Errorf("IncludeLowercase should be true, got %v", ptr.Deref(pwd.IncludeLowercase, false))
	}
	if pwd.IncludeNumbers == nil || !*pwd.IncludeNumbers {
		t.Errorf("IncludeNumbers should be true, got %v", ptr.Deref(pwd.IncludeNumbers, false))
	}
	if pwd.IncludeSymbols == nil || *pwd.IncludeSymbols != false {
		t.Errorf("IncludeSymbols should be false, got %v", ptr.Deref(pwd.IncludeSymbols, false))
	}
}

func TestNormalizeClaim_NilClaim(t *testing.T) {
	// Test that NormalizeClaim handles nil input gracefully
	NormalizeClaim(nil)
	// No panic is the success condition
}
