package controller

import (
	"context"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
)

const (
	// ReadyCondition indicates whether the SecretClaim is ready (secret created successfully)
	ReadyCondition = "Ready"
)

// UpdateStatus updates the SecretClaim status with a new condition and ObservedGeneration,
// then calls the client to update the status.
func UpdateStatus(ctx context.Context, r *SecretClaimReconciler, claim *secretfactoryv1alpha1.SecretClaim, condition metav1.Condition) error {
	// Set the condition timestamp if not already set
	if condition.ObservedGeneration == 0 {
		condition.ObservedGeneration = claim.Generation
	}
	if condition.LastTransitionTime.IsZero() {
		condition.LastTransitionTime = metav1.NewTime(time.Now())
	}

	// Update or add the condition
	meta.SetStatusCondition(&claim.Status.Conditions, condition)

	// Update observed generation
	claim.Status.ObservedGeneration = claim.Generation

	// Update the SecretClaim status in the cluster
	return r.Status().Update(ctx, claim)
}

// SetReadyCondition sets the Ready condition on the SecretClaim.
func SetReadyCondition(claim *secretfactoryv1alpha1.SecretClaim, status metav1.ConditionStatus, reason, message string) metav1.Condition {
	return metav1.Condition{
		Type:    ReadyCondition,
		Status:  status,
		Reason:  reason,
		Message: message,
	}
}

// SetErrorCondition sets an error condition on the SecretClaim (Ready=False).
func SetErrorCondition(claim *secretfactoryv1alpha1.SecretClaim, reason, message string) metav1.Condition {
	return metav1.Condition{
		Type:    ReadyCondition,
		Status:  metav1.ConditionFalse,
		Reason:  reason,
		Message: message,
	}
}
