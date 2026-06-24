package controller

import (
	"errors"
	"testing"
	"time"

	ctrl "sigs.k8s.io/controller-runtime"
)

func TestClassifyErrorNilError(t *testing.T) {
	result := ClassifyError(nil)
	expected := ctrl.Result{}
	if result != expected {
		t.Errorf("Expected empty result for nil error, got %+v", result)
	}
}

func TestClassifyErrorValidationErrors(t *testing.T) {
	tests := []struct {
		name        string
		err         error
		description string
	}{
		{
			name:        "cycle detected",
			err:         errors.New("template cycle detected: key1 -> key2 -> key1"),
			description: "should not requeue for cycle detection",
		},
		{
			name:        "no generator specified",
			err:         errors.New("no generator specified"),
			description: "should not requeue for missing generator",
		},
		{
			name:        "multiple generators specified",
			err:         errors.New("multiple generators specified (only one allowed)"),
			description: "should not requeue for multiple generators",
		},
		{
			name:        "at least one character set must be included",
			err:         errors.New("at least one character set must be included"),
			description: "should not requeue for invalid password config",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ClassifyError(tt.err)
			expected := ctrl.Result{}
			if result != expected {
				t.Errorf("%s: expected empty result, got %+v", tt.description, result)
			}
			// Verify RequeueAfter is zero
			if result.RequeueAfter != 0 {
				t.Errorf("%s: expected no requeue, got RequeueAfter=%v", tt.description, result.RequeueAfter)
			}
		})
	}
}

func TestClassifyErrorTransientErrors(t *testing.T) {
	tests := []struct {
		name        string
		err         error
		description string
	}{
		{
			name:        "api server unavailable",
			err:         errors.New("connection refused"),
			description: "should requeue for API connection issues",
		},
		{
			name:        "forbidden error",
			err:         errors.New("forbidden: User does not have permission"),
			description: "should requeue for transient permission issues",
		},
		{
			name:        "generic error",
			err:         errors.New("something went wrong"),
			description: "should requeue for unknown transient errors",
		},
		{
			name:        "wrapped error",
			err:         errors.New("failed to create secret: context deadline exceeded"),
			description: "should requeue for wrapped transient errors",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ClassifyError(tt.err)
			expected := ctrl.Result{RequeueAfter: 30 * time.Second}
			if result != expected {
				t.Errorf("%s: expected %+v, got %+v", tt.description, expected, result)
			}
			// Verify RequeueAfter is set correctly
			if result.RequeueAfter != 30*time.Second {
				t.Errorf("%s: expected RequeueAfter=30s, got %v", tt.description, result.RequeueAfter)
			}
		})
	}
}

func TestIsValidationError(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		expected bool
	}{
		{
			name:     "nil error",
			err:      nil,
			expected: false,
		},
		{
			name:     "cycle detected",
			err:      errors.New("template cycle detected"),
			expected: true,
		},
		{
			name:     "no generator specified",
			err:      errors.New("no generator specified"),
			expected: true,
		},
		{
			name:     "multiple generators",
			err:      errors.New("multiple generators specified"),
			expected: true,
		},
		{
			name:     "character set error",
			err:      errors.New("at least one character set must be included"),
			expected: true,
		},
		{
			name:     "wrapped validation error",
			err:      errors.New("failed to generate: no generator specified"),
			expected: true,
		},
		{
			name:     "transient error",
			err:      errors.New("connection timeout"),
			expected: false,
		},
		{
			name:     "api error",
			err:      errors.New("forbidden: insufficient permissions"),
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isValidationError(tt.err)
			if result != tt.expected {
				t.Errorf("Expected %v, got %v for error: %v", tt.expected, result, tt.err)
			}
		})
	}
}
