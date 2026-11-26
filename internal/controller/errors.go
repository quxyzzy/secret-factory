package controller

import (
	"errors"
	"strings"

	"github.com/quxyzzy/secret-factory/internal/generator"
)

// classifyGenerationError maps an error from GenerateSecretData (or claim spec
// validation) to a coarse, non-sensitive status reason/message pair (D6) and
// whether it's terminal (won't fix itself on retry). The detailed error is
// logged separately by the caller - never put into status/events.
func classifyGenerationError(err error) (terminal bool, reason, message string) {
	if err == nil {
		return false, "", ""
	}

	switch {
	case errors.Is(err, generator.ErrPolicyDenied):
		return true, "PolicyDenied", "one or more keys denied by operator policy"
	case errors.Is(err, generator.ErrSourceUnavailable):
		return false, "CopySourceUnavailable", "copy source for one or more keys is unavailable"
	}

	msg := err.Error()

	// GenerateSecretData wraps per-key errors as `key %q: %w` - unwrap once so
	// classification looks at the underlying generator error's own prefix
	// rather than substring-matching the full message (which contains the
	// caller-chosen key name and could itself contain "template", "bao", etc).
	inner := msg
	if u := errors.Unwrap(err); u != nil {
		inner = u.Error()
	}

	switch {
	case strings.Contains(msg, "cycle detected"):
		return true, "TemplateError", "key dependency cycle detected"
	case strings.HasPrefix(inner, "template"):
		return true, "TemplateError", "template for one or more keys is invalid"
	case strings.HasPrefix(inner, "bao:"):
		return false, "BaoReadFailed", "failed to read one or more keys from Bao"
	case strings.HasPrefix(inner, "dcr:"):
		return false, "DcrFailed", "dynamic client registration failed for one or more keys"
	case strings.HasPrefix(inner, "get SecretClass"):
		return false, "SecretClassUnavailable", "unable to resolve SecretClass for one or more keys"
	case strings.Contains(inner, "duplicate key name"),
		strings.Contains(inner, "neither generator nor secretClass"),
		strings.Contains(inner, "generator config must set exactly one field"):
		return true, "InvalidSpec", "secret claim spec is invalid"
	}

	return false, "GenerationFailed", "secret generation failed"
}
