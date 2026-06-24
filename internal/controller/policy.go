package controller

// IsNamespaceAllowed checks whether a claim in a given namespace is allowed by policy.
// If allowedNamespaces is empty, all namespaces are allowed.
// Otherwise, the claim's namespace must be in the allowedNamespaces list.
func IsNamespaceAllowed(claimNamespace string, allowedNamespaces []string) bool {
	// Empty allowlist means all namespaces are allowed
	if len(allowedNamespaces) == 0 {
		return true
	}

	// Check if claimNamespace is in the allowedNamespaces list
	for _, ns := range allowedNamespaces {
		if ns == claimNamespace {
			return true
		}
	}

	return false
}
