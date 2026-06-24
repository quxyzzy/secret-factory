package generator

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"

	"github.com/quxyzzy/secret-factory/api/v1alpha1"
)

// GenerateRandom generates a cryptographically secure random string based on the spec.
func GenerateRandom(spec *v1alpha1.RandomGenerator) (string, error) {
	// Validate length
	if spec.Length <= 0 || spec.Length > 65536 {
		return "", fmt.Errorf("invalid length: must be > 0 and <= 65536, got %d", spec.Length)
	}

	// Generate random bytes
	randomBytes := make([]byte, spec.Length)
	_, err := rand.Read(randomBytes)
	if err != nil {
		return "", fmt.Errorf("failed to generate random bytes: %w", err)
	}

	// Encode based on spec.Encoding (default to base64 if empty)
	encoding := spec.Encoding
	if encoding == "" {
		encoding = "base64"
	}

	switch encoding {
	case "raw":
		return string(randomBytes), nil
	case "hex":
		return hex.EncodeToString(randomBytes), nil
	case "base64":
		return base64.StdEncoding.EncodeToString(randomBytes), nil
	default:
		return "", fmt.Errorf("invalid encoding: %q", encoding)
	}
}
