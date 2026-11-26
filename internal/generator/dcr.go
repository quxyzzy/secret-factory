package generator

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	v1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
	"github.com/quxyzzy/secret-factory/internal/bao"
)

// maxDcrResponseBytes caps how much of a DCR provider's response body is read.
const maxDcrResponseBytes = 64 << 10

// dcrResponse is the subset of RFC 7591 fields we need.
type dcrResponse struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
}

// GenerateDcrClient registers an OIDC Dynamic Client (RFC 7591) with a provider
// resolved by name from operator policy config (D5), and returns a JSON string
// with client_id and client_secret.
func GenerateDcrClient(ctx context.Context, deps Deps, spec *v1alpha1.DcrClientGenerator) (string, error) {
	provider, ok := deps.Policy.DcrProvider(deps.Namespace, spec.Provider)
	if !ok {
		return "", fmt.Errorf("%w: dcr provider %q not allowed for namespace %q", ErrPolicyDenied, spec.Provider, deps.Namespace)
	}

	// Token is fetched with the operator's own Bao identity from a path fixed
	// by config, NOT the claim-controlled key path — not subject to BaoPathAllowed.
	tokenData, err := deps.Bao.Read(ctx, provider.TokenBaoPath)
	if err != nil {
		return "", fmt.Errorf("dcr: read provider token: %w", err)
	}
	token, err := bao.Field(tokenData, provider.TokenBaoKey)
	if err != nil {
		return "", fmt.Errorf("dcr: provider token field: %w", err)
	}

	reqBody := map[string]interface{}{
		"client_name": spec.ClientName,
	}
	if len(spec.RedirectURIs) > 0 {
		reqBody["redirect_uris"] = spec.RedirectURIs
	}
	if len(spec.GrantTypes) > 0 {
		reqBody["grant_types"] = spec.GrantTypes
	}
	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("dcr: marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, provider.URL+provider.RegistrationPath, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", fmt.Errorf("dcr: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+token)

	resp, err := deps.HTTP.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("dcr: request failed: %w", err)
	}
	defer resp.Body.Close()

	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxDcrResponseBytes))

	// Response body is never included in the error - it may carry sensitive
	// provider-side detail (D6).
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("dcr: registration failed with status %d", resp.StatusCode)
	}
	if readErr != nil {
		return "", fmt.Errorf("dcr: read response: %w", readErr)
	}

	var parsed dcrResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("dcr: parse response: %w", err)
	}
	if parsed.ClientID == "" {
		return "", fmt.Errorf("dcr: response missing client_id")
	}

	out, err := json.Marshal(parsed)
	if err != nil {
		return "", fmt.Errorf("dcr: marshal output: %w", err)
	}
	return string(out), nil
}
