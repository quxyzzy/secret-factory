package generator

import (
	"context"
	"fmt"

	v1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
	"github.com/quxyzzy/secret-factory/internal/bao"
	"github.com/quxyzzy/secret-factory/internal/config"
)

// GenerateBao fetches a single field from OpenBao using the given session,
// enforcing operator policy on the requested path before reading.
func GenerateBao(ctx context.Context, s *bao.Session, policy *config.Policy, claimNS string, spec *v1alpha1.BaoGenerator) (string, error) {
	if !policy.BaoPathAllowed(claimNS, spec.Path) {
		return "", fmt.Errorf("%w: bao path %q not allowed for namespace %q", ErrPolicyDenied, spec.Path, claimNS)
	}

	data, err := s.Read(ctx, spec.Path)
	if err != nil {
		return "", fmt.Errorf("bao: read %s: %w", spec.Path, err)
	}

	val, err := bao.Field(data, spec.Key)
	if err != nil {
		return "", fmt.Errorf("bao: path %s: %w", spec.Path, err)
	}
	return val, nil
}
