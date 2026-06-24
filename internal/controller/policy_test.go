package controller

import (
	"testing"
)

func TestIsNamespaceAllowed_EmptyAllowlist(t *testing.T) {
	tests := []struct {
		name              string
		claimNamespace    string
		allowedNamespaces []string
	}{
		{
			name:              "any namespace allowed when allowlist is empty",
			claimNamespace:    "default",
			allowedNamespaces: []string{},
		},
		{
			name:              "another namespace allowed when allowlist is empty",
			claimNamespace:    "kube-system",
			allowedNamespaces: []string{},
		},
		{
			name:              "any namespace allowed when allowlist is nil",
			claimNamespace:    "custom-ns",
			allowedNamespaces: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := IsNamespaceAllowed(tt.claimNamespace, tt.allowedNamespaces)
			if !result {
				t.Errorf("IsNamespaceAllowed: got false, want true for namespace %q with empty allowlist", tt.claimNamespace)
			}
		})
	}
}

func TestIsNamespaceAllowed_NamespaceInAllowlist(t *testing.T) {
	tests := []struct {
		name              string
		claimNamespace    string
		allowedNamespaces []string
	}{
		{
			name:              "single allowed namespace matches",
			claimNamespace:    "default",
			allowedNamespaces: []string{"default"},
		},
		{
			name:              "namespace matches in multi-item allowlist",
			claimNamespace:    "app-a",
			allowedNamespaces: []string{"app-a", "app-b", "app-c"},
		},
		{
			name:              "namespace is first in allowlist",
			claimNamespace:    "ns1",
			allowedNamespaces: []string{"ns1", "ns2", "ns3"},
		},
		{
			name:              "namespace is middle item in allowlist",
			claimNamespace:    "ns2",
			allowedNamespaces: []string{"ns1", "ns2", "ns3"},
		},
		{
			name:              "namespace is last item in allowlist",
			claimNamespace:    "ns3",
			allowedNamespaces: []string{"ns1", "ns2", "ns3"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := IsNamespaceAllowed(tt.claimNamespace, tt.allowedNamespaces)
			if !result {
				t.Errorf("IsNamespaceAllowed: got false, want true for namespace %q in allowlist", tt.claimNamespace)
			}
		})
	}
}

func TestIsNamespaceAllowed_NamespaceNotInAllowlist(t *testing.T) {
	tests := []struct {
		name              string
		claimNamespace    string
		allowedNamespaces []string
	}{
		{
			name:              "namespace not in single-item allowlist",
			claimNamespace:    "forbidden",
			allowedNamespaces: []string{"allowed"},
		},
		{
			name:              "namespace not in multi-item allowlist",
			claimNamespace:    "forbidden",
			allowedNamespaces: []string{"app-a", "app-b", "app-c"},
		},
		{
			name:              "similar namespace name not matched",
			claimNamespace:    "default-2",
			allowedNamespaces: []string{"default"},
		},
		{
			name:              "substring match is not allowed",
			claimNamespace:    "app-staging",
			allowedNamespaces: []string{"app"},
		},
		{
			name:              "case-sensitive match required",
			claimNamespace:    "Default",
			allowedNamespaces: []string{"default"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := IsNamespaceAllowed(tt.claimNamespace, tt.allowedNamespaces)
			if result {
				t.Errorf("IsNamespaceAllowed: got true, want false for namespace %q not in allowlist", tt.claimNamespace)
			}
		})
	}
}
