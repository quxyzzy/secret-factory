package controller

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/quxyzzy/secret-factory/internal/generator"
)

func TestClassifyGenerationErrorNil(t *testing.T) {
	terminal, reason, message := classifyGenerationError(nil)
	require.False(t, terminal)
	require.Empty(t, reason)
	require.Empty(t, message)
}

func TestClassifyGenerationError(t *testing.T) {
	tests := []struct {
		name         string
		err          error
		wantTerminal bool
		wantReason   string
	}{
		{
			name:         "policy denied",
			err:          fmt.Errorf("key %q: %w: bao path %q not allowed for namespace %q", "cert", generator.ErrPolicyDenied, "kv/data/other/x", "tenant-a"),
			wantTerminal: true,
			wantReason:   "PolicyDenied",
		},
		{
			name:         "copy source unavailable",
			err:          fmt.Errorf("key %q: %w: secret %q not found in namespace %q", "cert", generator.ErrSourceUnavailable, "src", "other-ns"),
			wantTerminal: false,
			wantReason:   "CopySourceUnavailable",
		},
		{
			name:         "cycle detected",
			err:          errors.New("cycle detected: a -> b -> a"),
			wantTerminal: true,
			wantReason:   "TemplateError",
		},
		{
			name:         "template error",
			err:          fmt.Errorf("key %q: %w", "cert", fmt.Errorf("template references unknown key %q", "missing")),
			wantTerminal: true,
			wantReason:   "TemplateError",
		},
		{
			name:         "bao read failed",
			err:          fmt.Errorf("key %q: %w", "cert", fmt.Errorf("bao: read kv/data/x: connection refused")),
			wantTerminal: false,
			wantReason:   "BaoReadFailed",
		},
		{
			name:         "dcr failed",
			err:          fmt.Errorf("key %q: %w", "client", fmt.Errorf("dcr: request failed: timeout")),
			wantTerminal: false,
			wantReason:   "DcrFailed",
		},
		{
			name:         "secretclass unavailable",
			err:          fmt.Errorf("key %q: %w", "cert", fmt.Errorf("get SecretClass tenant-a/foo: not found")),
			wantTerminal: false,
			wantReason:   "SecretClassUnavailable",
		},
		{
			name:         "invalid spec duplicate key",
			err:          errors.New(`duplicate key name: "cert"`),
			wantTerminal: true,
			wantReason:   "InvalidSpec",
		},
		{
			name:         "unclassified falls back to generic",
			err:          errors.New("something unexpected"),
			wantTerminal: false,
			wantReason:   "GenerationFailed",
		},
		{
			// A key literally named "template_cfg" hitting a transient Bao
			// error must not become terminal just because "template" appears
			// in the wrapped message.
			name:         "bao error on a key named template_cfg stays transient",
			err:          fmt.Errorf("key %q: %w", "template_cfg", fmt.Errorf("bao: read kv/data/x: connection refused")),
			wantTerminal: false,
			wantReason:   "BaoReadFailed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			terminal, reason, message := classifyGenerationError(tt.err)
			require.Equal(t, tt.wantTerminal, terminal)
			require.Equal(t, tt.wantReason, reason)
			require.NotEmpty(t, message)
			// D6: the coarse message must never leak the detailed error text
			// (namespaces, paths, secret names).
			require.NotContains(t, message, "kv/data")
			require.NotContains(t, message, "other-ns")
			require.NotContains(t, message, "tenant-a")
		})
	}
}
