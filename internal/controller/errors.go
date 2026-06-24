package controller

import (
	"strings"
	"time"

	ctrl "sigs.k8s.io/controller-runtime"
)

// ClassifyError determines if an error should be retried and when.
// Terminal errors (configuration issues) return no requeue.
// Transient errors (API failures, temporary issues) return requeue with backoff.
func ClassifyError(err error) ctrl.Result {
	if err == nil {
		return ctrl.Result{}
	}

	// Check for terminal errors (validation failures)
	if isValidationError(err) {
		// Don't requeue - configuration is invalid
		return ctrl.Result{}
	}

	// Transient errors - requeue with backoff
	return ctrl.Result{RequeueAfter: 30 * time.Second}
}

// isValidationError checks if error is a terminal validation failure that won't fix itself.
func isValidationError(err error) bool {
	if err == nil {
		return false
	}

	errStr := err.Error()
	terminalErrors := []string{
		"cycle detected",
		"no generator specified",
		"multiple generators specified",
		"at least one character set must be included",
	}

	for _, terminal := range terminalErrors {
		if strings.Contains(errStr, terminal) {
			return true
		}
	}

	return false
}
