package generator

import (
	"encoding/base64"
	"encoding/hex"
	"testing"

	"github.com/quxyzzy/secret-factory/api/v1alpha1"
)

func TestGenerateRandomRawEncoding(t *testing.T) {
	spec := &v1alpha1.RandomGenerator{
		Length:   32,
		Encoding: "raw",
	}

	result, err := GenerateRandom(spec)
	if err != nil {
		t.Fatalf("GenerateRandom failed: %v", err)
	}

	if len(result) != 32 {
		t.Errorf("expected length 32, got %d", len(result))
	}
}

func TestGenerateRandomHexEncoding(t *testing.T) {
	spec := &v1alpha1.RandomGenerator{
		Length:   16,
		Encoding: "hex",
	}

	result, err := GenerateRandom(spec)
	if err != nil {
		t.Fatalf("GenerateRandom failed: %v", err)
	}

	// 16 bytes encoded as hex should be 32 characters (2 chars per byte)
	if len(result) != 32 {
		t.Errorf("expected hex length 32, got %d", len(result))
	}

	// Verify it's valid hex
	_, err = hex.DecodeString(result)
	if err != nil {
		t.Errorf("result is not valid hex: %v", err)
	}
}

func TestGenerateRandomBase64Encoding(t *testing.T) {
	spec := &v1alpha1.RandomGenerator{
		Length:   24,
		Encoding: "base64",
	}

	result, err := GenerateRandom(spec)
	if err != nil {
		t.Fatalf("GenerateRandom failed: %v", err)
	}

	// 24 bytes encoded as base64 should be 32 characters (base64 expands ~33%)
	// 24 bytes -> ceil(24*8/6) = 32 chars
	if len(result) != 32 {
		t.Errorf("expected base64 length 32, got %d", len(result))
	}

	// Verify it's valid base64
	_, err = base64.StdEncoding.DecodeString(result)
	if err != nil {
		t.Errorf("result is not valid base64: %v", err)
	}
}

func TestGenerateRandomDefaultEncoding(t *testing.T) {
	// When encoding is empty, should default to base64
	spec := &v1alpha1.RandomGenerator{
		Length:   16,
		Encoding: "",
	}

	result, err := GenerateRandom(spec)
	if err != nil {
		t.Fatalf("GenerateRandom failed: %v", err)
	}

	// Verify it's valid base64
	decoded, err := base64.StdEncoding.DecodeString(result)
	if err != nil {
		t.Errorf("result is not valid base64: %v", err)
	}

	if len(decoded) != 16 {
		t.Errorf("expected decoded length 16, got %d", len(decoded))
	}
}

func TestGenerateRandomLengthValidation(t *testing.T) {
	tests := []struct {
		name   string
		length int32
		valid  bool
	}{
		{"zero length", 0, false},
		{"negative length", -1, false},
		{"valid min length", 1, true},
		{"valid normal length", 32, true},
		{"valid max length", 65536, true},
		{"above max length", 65537, false},
		{"way above max length", 100000, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec := &v1alpha1.RandomGenerator{
				Length:   tt.length,
				Encoding: "base64",
			}

			result, err := GenerateRandom(spec)

			if tt.valid {
				if err != nil {
					t.Errorf("expected valid length %d but got error: %v", tt.length, err)
				}
				if result == "" {
					t.Error("expected non-empty result for valid length")
				}
			} else {
				if err == nil {
					t.Errorf("expected error for invalid length %d but got none", tt.length)
				}
				if result != "" {
					t.Errorf("expected empty result for invalid length, got %q", result)
				}
			}
		})
	}
}

func TestGenerateRandomInvalidEncoding(t *testing.T) {
	spec := &v1alpha1.RandomGenerator{
		Length:   32,
		Encoding: "invalid",
	}

	result, err := GenerateRandom(spec)

	if err == nil {
		t.Error("expected error for invalid encoding but got none")
	}

	if result != "" {
		t.Errorf("expected empty result for invalid encoding, got %q", result)
	}
}

func TestGenerateRandomRandomness(t *testing.T) {
	// Generate multiple random values and verify they are different
	spec := &v1alpha1.RandomGenerator{
		Length:   32,
		Encoding: "hex",
	}

	results := make(map[string]bool)
	iterations := 10

	for i := 0; i < iterations; i++ {
		result, err := GenerateRandom(spec)
		if err != nil {
			t.Fatalf("GenerateRandom failed: %v", err)
		}

		if results[result] {
			t.Error("generated duplicate value, randomness check failed")
		}

		results[result] = true
	}

	if len(results) != iterations {
		t.Errorf("expected %d unique values, got %d", iterations, len(results))
	}
}

func TestGenerateRandomLargeLength(t *testing.T) {
	spec := &v1alpha1.RandomGenerator{
		Length:   65536,
		Encoding: "base64",
	}

	result, err := GenerateRandom(spec)
	if err != nil {
		t.Fatalf("GenerateRandom failed: %v", err)
	}

	if result == "" {
		t.Error("expected non-empty result for large length")
	}

	decoded, err := base64.StdEncoding.DecodeString(result)
	if err != nil {
		t.Errorf("result is not valid base64: %v", err)
	}

	if len(decoded) != 65536 {
		t.Errorf("expected decoded length 65536, got %d", len(decoded))
	}
}

func TestGenerateRandomSmallLength(t *testing.T) {
	spec := &v1alpha1.RandomGenerator{
		Length:   1,
		Encoding: "hex",
	}

	result, err := GenerateRandom(spec)
	if err != nil {
		t.Fatalf("GenerateRandom failed: %v", err)
	}

	// 1 byte as hex is 2 characters
	if len(result) != 2 {
		t.Errorf("expected hex length 2 for 1 byte, got %d", len(result))
	}
}
