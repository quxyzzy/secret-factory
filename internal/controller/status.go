package controller

import (
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
)

const (
	// ReadyCondition indicates whether the SecretClaim is ready (secret created successfully)
	ReadyCondition = "Ready"
)

// setReadyCondition sets the Ready condition and ObservedGeneration on claim in
// place. The caller (Reconcile's deferred status writer) is responsible for
// persisting the change via a single Status().Patch call.
func setReadyCondition(claim *secretfactoryv1alpha1.SecretClaim, status metav1.ConditionStatus, reason, message string) {
	meta.SetStatusCondition(&claim.Status.Conditions, metav1.Condition{
		Type:               ReadyCondition,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: claim.Generation,
	})
	claim.Status.ObservedGeneration = claim.Generation
}

// readyReason returns the current Ready condition's Reason, or "" if unset.
func readyReason(claim *secretfactoryv1alpha1.SecretClaim) string {
	cond := meta.FindStatusCondition(claim.Status.Conditions, ReadyCondition)
	if cond == nil {
		return ""
	}
	return cond.Reason
}
