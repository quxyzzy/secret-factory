package generator

import (
	"strings"
	"testing"

	v1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
	"k8s.io/utils/ptr"
)

// TestGeneratePasswordBasic tests basic password generation with default settings
func TestGeneratePasswordBasic(t *testing.T) {
	spec := &v1alpha1.PasswordGenerator{
		Length:           16,
		IncludeUppercase: ptr.To(true),
		IncludeLowercase: ptr.To(true),
		IncludeNumbers:   ptr.To(true),
		IncludeSymbols:   ptr.To(false),
	}

	password, err := GeneratePassword(spec)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(password) != 16 {
		t.Errorf("expected password length 16, got %d", len(password))
	}
}

// TestGeneratePasswordAllCharacterSets tests password generation with all character sets
func TestGeneratePasswordAllCharacterSets(t *testing.T) {
	spec := &v1alpha1.PasswordGenerator{
		Length:           32,
		IncludeUppercase: ptr.To(true),
		IncludeLowercase: ptr.To(true),
		IncludeNumbers:   ptr.To(true),
		IncludeSymbols:   ptr.To(true),
	}

	password, err := GeneratePassword(spec)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(password) != 32 {
		t.Errorf("expected password length 32, got %d", len(password))
	}

	hasUppercase := hasCharInSet(password, uppercaseChars)
	hasLowercase := hasCharInSet(password, lowercaseChars)
	hasNumbers := hasCharInSet(password, numberChars)
	hasSymbols := hasCharInSet(password, symbolChars)

	if !hasUppercase {
		t.Error("password missing uppercase character")
	}
	if !hasLowercase {
		t.Error("password missing lowercase character")
	}
	if !hasNumbers {
		t.Error("password missing numeric character")
	}
	if !hasSymbols {
		t.Error("password missing symbol character")
	}
}

// TestGeneratePasswordUppercaseOnly tests password with only uppercase
func TestGeneratePasswordUppercaseOnly(t *testing.T) {
	spec := &v1alpha1.PasswordGenerator{
		Length:           16,
		IncludeUppercase: ptr.To(true),
		IncludeLowercase: ptr.To(false),
		IncludeNumbers:   ptr.To(false),
		IncludeSymbols:   ptr.To(false),
	}

	password, err := GeneratePassword(spec)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(password) != 16 {
		t.Errorf("expected password length 16, got %d", len(password))
	}

	for _, ch := range password {
		if !strings.ContainsRune(uppercaseChars, ch) {
			t.Errorf("password contains invalid character: %c", ch)
		}
	}
}

// TestGeneratePasswordLowercaseOnly tests password with only lowercase
func TestGeneratePasswordLowercaseOnly(t *testing.T) {
	spec := &v1alpha1.PasswordGenerator{
		Length:           16,
		IncludeUppercase: ptr.To(false),
		IncludeLowercase: ptr.To(true),
		IncludeNumbers:   ptr.To(false),
		IncludeSymbols:   ptr.To(false),
	}

	password, err := GeneratePassword(spec)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	for _, ch := range password {
		if !strings.ContainsRune(lowercaseChars, ch) {
			t.Errorf("password contains invalid character: %c", ch)
		}
	}
}

// TestGeneratePasswordNumbersOnly tests password with only numbers
func TestGeneratePasswordNumbersOnly(t *testing.T) {
	spec := &v1alpha1.PasswordGenerator{
		Length:           16,
		IncludeUppercase: ptr.To(false),
		IncludeLowercase: ptr.To(false),
		IncludeNumbers:   ptr.To(true),
		IncludeSymbols:   ptr.To(false),
	}

	password, err := GeneratePassword(spec)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	for _, ch := range password {
		if !strings.ContainsRune(numberChars, ch) {
			t.Errorf("password contains invalid character: %c", ch)
		}
	}
}

// TestGeneratePasswordSymbolsOnly tests password with only symbols
func TestGeneratePasswordSymbolsOnly(t *testing.T) {
	spec := &v1alpha1.PasswordGenerator{
		Length:           16,
		IncludeUppercase: ptr.To(false),
		IncludeLowercase: ptr.To(false),
		IncludeNumbers:   ptr.To(false),
		IncludeSymbols:   ptr.To(true),
	}

	password, err := GeneratePassword(spec)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	for _, ch := range password {
		if !strings.ContainsRune(symbolChars, ch) {
			t.Errorf("password contains invalid character: %c", ch)
		}
	}
}

// TestGeneratePasswordLengthTooShort tests validation rejects password length < 8
func TestGeneratePasswordLengthTooShort(t *testing.T) {
	spec := &v1alpha1.PasswordGenerator{
		Length:           7,
		IncludeUppercase: ptr.To(true),
		IncludeLowercase: ptr.To(true),
		IncludeNumbers:   ptr.To(true),
		IncludeSymbols:   ptr.To(false),
	}

	_, err := GeneratePassword(spec)
	if err == nil {
		t.Error("expected error for length < 8")
	}
}

// TestGeneratePasswordLengthTooLong tests validation rejects password length > 65536
func TestGeneratePasswordLengthTooLong(t *testing.T) {
	spec := &v1alpha1.PasswordGenerator{
		Length:           65537,
		IncludeUppercase: ptr.To(true),
		IncludeLowercase: ptr.To(true),
		IncludeNumbers:   ptr.To(true),
		IncludeSymbols:   ptr.To(false),
	}

	_, err := GeneratePassword(spec)
	if err == nil {
		t.Error("expected error for length > 65536")
	}
}

// TestGeneratePasswordValidLengthBoundaries tests minimum and maximum valid lengths
func TestGeneratePasswordValidLengthBoundaries(t *testing.T) {
	tests := []struct {
		name   string
		length int32
	}{
		{"minimum", 8},
		{"maximum", 65536},
		{"middle", 256},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec := &v1alpha1.PasswordGenerator{
				Length:           tt.length,
				IncludeUppercase: ptr.To(true),
				IncludeLowercase: ptr.To(true),
				IncludeNumbers:   ptr.To(true),
				IncludeSymbols:   ptr.To(false),
			}

			password, err := GeneratePassword(spec)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if int32(len(password)) != tt.length {
				t.Errorf("expected length %d, got %d", tt.length, len(password))
			}
		})
	}
}

// TestGeneratePasswordExcludeCharacters tests that excluded characters are not in password
func TestGeneratePasswordExcludeCharacters(t *testing.T) {
	exclude := "aeiouAEIOU"
	spec := &v1alpha1.PasswordGenerator{
		Length:            16,
		IncludeUppercase:  ptr.To(true),
		IncludeLowercase:  ptr.To(true),
		IncludeNumbers:    ptr.To(true),
		IncludeSymbols:    ptr.To(false),
		ExcludeCharacters: &exclude,
	}

	password, err := GeneratePassword(spec)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	for _, excluded := range exclude {
		if strings.ContainsRune(password, excluded) {
			t.Errorf("password contains excluded character: %c", excluded)
		}
	}
}

// TestGeneratePasswordExcludeCharactersEmpty tests exclude with empty string
func TestGeneratePasswordExcludeCharactersEmpty(t *testing.T) {
	exclude := ""
	spec := &v1alpha1.PasswordGenerator{
		Length:            16,
		IncludeUppercase:  ptr.To(true),
		IncludeLowercase:  ptr.To(true),
		IncludeNumbers:    ptr.To(true),
		IncludeSymbols:    ptr.To(false),
		ExcludeCharacters: &exclude,
	}

	password, err := GeneratePassword(spec)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(password) != 16 {
		t.Errorf("expected password length 16, got %d", len(password))
	}
}

// TestGeneratePasswordExcludeAllCharacters tests that excluding all characters is rejected
func TestGeneratePasswordExcludeAllCharacters(t *testing.T) {
	exclude := uppercaseChars + lowercaseChars + numberChars + symbolChars
	spec := &v1alpha1.PasswordGenerator{
		Length:            16,
		IncludeUppercase:  ptr.To(true),
		IncludeLowercase:  ptr.To(true),
		IncludeNumbers:    ptr.To(true),
		IncludeSymbols:    ptr.To(true),
		ExcludeCharacters: &exclude,
	}

	_, err := GeneratePassword(spec)
	if err == nil {
		t.Error("expected error when all characters are excluded")
	}
}

// TestGeneratePasswordNoCharacterSetsSelected tests that an error is returned when no character sets are selected
func TestGeneratePasswordNoCharacterSetsSelected(t *testing.T) {
	spec := &v1alpha1.PasswordGenerator{
		Length:           16,
		IncludeUppercase: ptr.To(false),
		IncludeLowercase: ptr.To(false),
		IncludeNumbers:   ptr.To(false),
		IncludeSymbols:   ptr.To(false),
	}

	_, err := GeneratePassword(spec)
	if err == nil {
		t.Error("expected error when no character sets are selected")
	}
}

// TestGeneratePasswordNilSpec tests that nil spec is rejected
func TestGeneratePasswordNilSpec(t *testing.T) {
	_, err := GeneratePassword(nil)
	if err == nil {
		t.Error("expected error for nil spec")
	}
}

// TestGeneratePasswordUniqueness tests that generated passwords are unique (randomness)
func TestGeneratePasswordUniqueness(t *testing.T) {
	spec := &v1alpha1.PasswordGenerator{
		Length:           32,
		IncludeUppercase: ptr.To(true),
		IncludeLowercase: ptr.To(true),
		IncludeNumbers:   ptr.To(true),
		IncludeSymbols:   ptr.To(true),
	}

	passwords := make(map[string]bool)
	for i := 0; i < 100; i++ {
		password, err := GeneratePassword(spec)
		if err != nil {
			t.Fatalf("unexpected error on iteration %d: %v", i, err)
		}

		if passwords[password] {
			t.Error("duplicate password generated - randomness issue")
		}
		passwords[password] = true
	}

	if len(passwords) < 99 {
		t.Errorf("expected at least 99 unique passwords, got %d", len(passwords))
	}
}

// TestGeneratePasswordCompositionValidation tests that composition constraints are enforced
func TestGeneratePasswordCompositionValidation(t *testing.T) {
	tests := []struct {
		name             string
		uppercase        bool
		lowercase        bool
		numbers          bool
		symbols          bool
		expectedComposed bool
	}{
		{
			name:             "all types required",
			uppercase:        true,
			lowercase:        true,
			numbers:          true,
			symbols:          true,
			expectedComposed: true,
		},
		{
			name:             "upper and lower",
			uppercase:        true,
			lowercase:        true,
			numbers:          false,
			symbols:          false,
			expectedComposed: true,
		},
		{
			name:             "numbers only",
			uppercase:        false,
			lowercase:        false,
			numbers:          true,
			symbols:          false,
			expectedComposed: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec := &v1alpha1.PasswordGenerator{
				Length:           64,
				IncludeUppercase: ptr.To(tt.uppercase),
				IncludeLowercase: ptr.To(tt.lowercase),
				IncludeNumbers:   ptr.To(tt.numbers),
				IncludeSymbols:   ptr.To(tt.symbols),
			}

			password, err := GeneratePassword(spec)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if tt.uppercase {
				if !hasCharInSet(password, uppercaseChars) {
					t.Error("password missing required uppercase character")
				}
			}
			if tt.lowercase {
				if !hasCharInSet(password, lowercaseChars) {
					t.Error("password missing required lowercase character")
				}
			}
			if tt.numbers {
				if !hasCharInSet(password, numberChars) {
					t.Error("password missing required numeric character")
				}
			}
			if tt.symbols {
				if !hasCharInSet(password, symbolChars) {
					t.Error("password missing required symbol character")
				}
			}
		})
	}
}

// TestGeneratePasswordMinimalComposition tests minimum length with all character sets
func TestGeneratePasswordMinimalComposition(t *testing.T) {
	spec := &v1alpha1.PasswordGenerator{
		Length:           4,
		IncludeUppercase: ptr.To(true),
		IncludeLowercase: ptr.To(true),
		IncludeNumbers:   ptr.To(true),
		IncludeSymbols:   ptr.To(true),
	}

	_, err := GeneratePassword(spec)
	if err == nil {
		t.Error("expected error for length 4 with 4 required character sets")
	}
}

// TestGeneratePasswordExactCompositionLength tests exact length matching required character sets
func TestGeneratePasswordExactCompositionLength(t *testing.T) {
	spec := &v1alpha1.PasswordGenerator{
		Length:           8,
		IncludeUppercase: ptr.To(true),
		IncludeLowercase: ptr.To(true),
		IncludeNumbers:   ptr.To(true),
		IncludeSymbols:   ptr.To(false),
	}

	// Length 8 with 3 required character sets should work (7 base + 1 extra)
	password, err := GeneratePassword(spec)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(password) != 8 {
		t.Errorf("expected length 8, got %d", len(password))
	}

	// Verify composition
	if !hasCharInSet(password, uppercaseChars) ||
		!hasCharInSet(password, lowercaseChars) ||
		!hasCharInSet(password, numberChars) {
		t.Error("password missing required character type")
	}
}

// TestGeneratePasswordLargeLength tests generation of large passwords
func TestGeneratePasswordLargeLength(t *testing.T) {
	spec := &v1alpha1.PasswordGenerator{
		Length:           1024,
		IncludeUppercase: ptr.To(true),
		IncludeLowercase: ptr.To(true),
		IncludeNumbers:   ptr.To(true),
		IncludeSymbols:   ptr.To(false),
	}

	password, err := GeneratePassword(spec)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(password) != 1024 {
		t.Errorf("expected length 1024, got %d", len(password))
	}
}

// TestGeneratePasswordExcludePartialSet tests excluding some characters from a set
func TestGeneratePasswordExcludePartialSet(t *testing.T) {
	exclude := "aeiouAEIOU0123456789"
	spec := &v1alpha1.PasswordGenerator{
		Length:            32,
		IncludeUppercase:  ptr.To(true),
		IncludeLowercase:  ptr.To(true),
		IncludeNumbers:    ptr.To(true),
		IncludeSymbols:    ptr.To(false),
		ExcludeCharacters: &exclude,
	}

	password, err := GeneratePassword(spec)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify none of the excluded characters are present
	for _, excluded := range exclude {
		if strings.ContainsRune(password, excluded) {
			t.Errorf("password contains excluded character: %c", excluded)
		}
	}

	// Verify remaining characters are valid
	for _, ch := range password {
		valid := strings.ContainsRune(uppercaseChars, ch) ||
			strings.ContainsRune(lowercaseChars, ch) ||
			strings.ContainsRune(numberChars, ch)
		if !valid {
			t.Errorf("password contains invalid character: %c", ch)
		}
	}
}

// Helper function to check if password contains at least one character from a set
func hasCharInSet(password, charset string) bool {
	charSet := make(map[rune]bool)
	for _, ch := range charset {
		charSet[ch] = true
	}

	for _, ch := range password {
		if charSet[ch] {
			return true
		}
	}
	return false
}
