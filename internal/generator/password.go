package generator

import (
	"crypto/rand"
	"fmt"
	"math/big"

	v1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
)

const (
	uppercaseChars = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	lowercaseChars = "abcdefghijklmnopqrstuvwxyz"
	numberChars    = "0123456789"
	symbolChars    = "!@#$%^&*()-_=+[]{}|;:,.<>?"
)

// GeneratePassword generates a random password according to the specification.
// It validates the spec parameters, builds a charset from the include flags,
// removes excluded characters, and generates a password that meets composition constraints.
func GeneratePassword(spec *v1alpha1.PasswordGenerator) (string, error) {
	if spec == nil {
		return "", fmt.Errorf("password generator spec is nil")
	}

	// Validate length constraints
	if spec.Length < 8 {
		return "", fmt.Errorf("password length must be at least 8, got %d", spec.Length)
	}
	if spec.Length > 65536 {
		return "", fmt.Errorf("password length must not exceed 65536, got %d", spec.Length)
	}

	// Build charset from include flags
	charset := ""
	requiredCharSets := []string{}

	if spec.IncludeUppercase != nil && *spec.IncludeUppercase {
		charset += uppercaseChars
		requiredCharSets = append(requiredCharSets, uppercaseChars)
	}

	if spec.IncludeLowercase != nil && *spec.IncludeLowercase {
		charset += lowercaseChars
		requiredCharSets = append(requiredCharSets, lowercaseChars)
	}

	if spec.IncludeNumbers != nil && *spec.IncludeNumbers {
		charset += numberChars
		requiredCharSets = append(requiredCharSets, numberChars)
	}

	if spec.IncludeSymbols != nil && *spec.IncludeSymbols {
		charset += symbolChars
		requiredCharSets = append(requiredCharSets, symbolChars)
	}

	// Ensure at least one character set is selected
	if charset == "" {
		return "", fmt.Errorf("at least one character set must be included (uppercase, lowercase, numbers, or symbols)")
	}

	// Remove excluded characters if specified
	if spec.ExcludeCharacters != nil && *spec.ExcludeCharacters != "" {
		excludeMap := make(map[rune]bool)
		for _, ch := range *spec.ExcludeCharacters {
			excludeMap[ch] = true
		}

		filtered := ""
		for _, ch := range charset {
			if !excludeMap[ch] {
				filtered += string(ch)
			}
		}

		if filtered == "" {
			return "", fmt.Errorf("all characters were excluded, no valid characters remain")
		}

		charset = filtered

		// Also filter the required character sets
		filteredRequiredCharSets := []string{}
		for _, reqSet := range requiredCharSets {
			filteredSet := ""
			for _, ch := range reqSet {
				if !excludeMap[ch] {
					filteredSet += string(ch)
				}
			}
			if filteredSet != "" {
				filteredRequiredCharSets = append(filteredRequiredCharSets, filteredSet)
			}
		}
		requiredCharSets = filteredRequiredCharSets
	}

	// Validate that composition constraints can be met
	if spec.Length < int32(len(requiredCharSets)) {
		return "", fmt.Errorf("password length %d is less than the number of required character sets %d", spec.Length, len(requiredCharSets))
	}

	// Generate password with composition validation
	password, err := generatePasswordWithComposition(charset, int(spec.Length), requiredCharSets)
	if err != nil {
		return "", fmt.Errorf("password generation failed: %w", err)
	}

	// Validate that the password contains all required character types
	if !validateComposition(password, requiredCharSets) {
		return "", fmt.Errorf("failed to generate password with required character composition")
	}

	return password, nil
}

// generatePasswordWithComposition generates a password ensuring each required character set has at least one character.
func generatePasswordWithComposition(charset string, length int, requiredCharSets []string) (string, error) {
	if length == 0 || charset == "" {
		return "", nil
	}

	password := make([]rune, length)

	// First, place at least one character from each required set
	for i, reqSet := range requiredCharSets {
		if i < len(password) {
			randIdx, err := rand.Int(rand.Reader, big.NewInt(int64(len(reqSet))))
			if err != nil {
				return "", fmt.Errorf("crypto/rand failure: %w", err)
			}
			password[i] = rune(reqSet[randIdx.Int64()])
		}
	}

	// Fill the rest with random characters from the full charset
	for i := len(requiredCharSets); i < len(password); i++ {
		randIdx, err := rand.Int(rand.Reader, big.NewInt(int64(len(charset))))
		if err != nil {
			return "", fmt.Errorf("crypto/rand failure: %w", err)
		}
		password[i] = rune(charset[randIdx.Int64()])
	}

	// Shuffle the password to avoid predictable patterns
	if err := shuffleRunes(password); err != nil {
		return "", err
	}

	return string(password), nil
}

// shuffleRunes performs a Fisher-Yates shuffle on the rune slice
func shuffleRunes(runes []rune) error {
	for i := len(runes) - 1; i > 0; i-- {
		randIdx, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return fmt.Errorf("crypto/rand failure during shuffle: %w", err)
		}
		j := int(randIdx.Int64())
		runes[i], runes[j] = runes[j], runes[i]
	}
	return nil
}

// validateComposition verifies that the password contains at least one character from each required set
func validateComposition(password string, requiredCharSets []string) bool {
	for _, reqSet := range requiredCharSets {
		found := false
		reqMap := make(map[rune]bool)
		for _, ch := range reqSet {
			reqMap[ch] = true
		}

		for _, ch := range password {
			if reqMap[ch] {
				found = true
				break
			}
		}

		if !found {
			return false
		}
	}
	return true
}
