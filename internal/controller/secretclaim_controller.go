package controller

import (
	"bytes"
	"context"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/log"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
	"github.com/quxyzzy/secret-factory/internal/rotation"
)

// SecretClaimReconciler reconciles a SecretClaim object
type SecretClaimReconciler struct {
	client.Client
	Scheme            *runtime.Scheme
	Recorder          record.EventRecorder
	AllowedNamespaces []string
}

//+kubebuilder:rbac:groups=secretfactory.io,resources=secretclaims,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:groups=secretfactory.io,resources=secretclaims/status,verbs=get;update;patch
//+kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch;create;update;patch
//+kubebuilder:rbac:groups="",resources=events,verbs=create;patch

// Reconcile implements the reconciliation loop for SecretClaim resources.
// It is invoked whenever a SecretClaim or its related Secrets change.
func (r *SecretClaimReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)
	start := time.Now()

	// Fetch the SecretClaim instance
	secretClaim := &secretfactoryv1alpha1.SecretClaim{}
	if err := r.Get(ctx, req.NamespacedName, secretClaim); err != nil {
		if apierrors.IsNotFound(err) {
			// Object not found, could have been deleted after reconcile request
			// Owned objects are automatically garbage collected
			logger.Info("SecretClaim resource not found, ignoring since object must be deleted")
			return ctrl.Result{}, nil
		}
		logger.Error(err, "unable to fetch SecretClaim")
		secretsTotal.WithLabelValues("error").Inc()
		reconcileDuration.Observe(time.Since(start).Seconds())
		return ClassifyError(err), err
	}

	logger.Info("reconciling SecretClaim", "name", secretClaim.Name, "namespace", secretClaim.Namespace)

	// Normalize the claim to ensure all defaults are applied
	NormalizeClaim(secretClaim)

	// Enforce namespace policy
	allowedNamespaces := r.AllowedNamespaces

	if !IsNamespaceAllowed(secretClaim.Namespace, allowedNamespaces) {
		logger.Info("namespace not allowed by policy", "namespace", secretClaim.Namespace)
		r.Recorder.Event(secretClaim, corev1.EventTypeWarning, "DeniedByPolicy", "Namespace not allowed")
		condition := SetErrorCondition(secretClaim, "DeniedByPolicy", "Namespace not allowed by policy")
		if err := UpdateStatus(ctx, r, secretClaim, condition); err != nil {
			logger.Error(err, "failed to update status for denied namespace")
		}
		reconcileDuration.Observe(time.Since(start).Seconds())
		// Return without requeue (terminal error)
		return ctrl.Result{}, nil
	}

	// Check if secret already exists
	// Track whether secret existed from our initial check
	// (this avoids a second fetch / TOCTOU race)
	existingSecret := &corev1.Secret{}
	secretKey := types.NamespacedName{
		Name:      secretClaim.Spec.SecretName,
		Namespace: secretClaim.Namespace,
	}
	err := r.Get(ctx, secretKey, existingSecret)
	secretExists := (err == nil)
	rotationDue := false
	var nextRotationTime time.Time

	if err == nil {
		// Secret exists
		// Check if secret is immutable - if so, block any updates
		if existingSecret.Immutable != nil && *existingSecret.Immutable {
			logger.Info("skipping update of immutable secret", "secretName", existingSecret.Name)
			secretClaim.Status.SecretRef = &corev1.LocalObjectReference{Name: secretClaim.Spec.SecretName}
			condition := SetReadyCondition(secretClaim, metav1.ConditionTrue, "ImmutableSecretExists", "Immutable secret exists, updates blocked")
			if err := UpdateStatus(ctx, r, secretClaim, condition); err != nil {
				logger.Error(err, "failed to update status for immutable secret")
			}
			reconcileDuration.Observe(time.Since(start).Seconds())
			return ctrl.Result{}, nil
		}

		// Check if rotation is due
		if secretClaim.Spec.Rotation != nil {
			var statusRotation *secretfactoryv1alpha1.RotationStatus
			if secretClaim.Status.Rotation != nil {
				statusRotation = secretClaim.Status.Rotation
			}
			rotationDue, nextRotationTime = rotation.IsRotationDue(secretClaim.Spec.Rotation, statusRotation)

			// Check manual rotation trigger
			if !rotationDue {
				if ann := secretClaim.Annotations["secretfactory.io/rotate"]; ann != "" {
					rotationDue = true
					logger.Info("manual rotation triggered via annotation")
				}
			}
		}

		if secretClaim.Spec.Policy.CreateMode == "IfNotExists" && !rotationDue {
			// Skip generation, secret already exists
			logger.Info("secret already exists, skipping generation", "secretName", secretClaim.Spec.SecretName)
			r.Recorder.Event(secretClaim, corev1.EventTypeNormal, "SecretExists", "Secret already exists, skipped")
			secretClaim.Status.SecretRef = &corev1.LocalObjectReference{Name: secretClaim.Spec.SecretName}
			condition := SetReadyCondition(secretClaim, metav1.ConditionTrue, "SecretExists", "Secret already exists, no action taken")
			if err := UpdateStatus(ctx, r, secretClaim, condition); err != nil {
				logger.Error(err, "failed to update status for existing secret")
			}
			secretsTotal.WithLabelValues("skipped").Inc()
			reconcileDuration.Observe(time.Since(start).Seconds())

			// Schedule next rotation check if configured
			if !nextRotationTime.IsZero() {
				requeue := time.Until(nextRotationTime)
				if requeue > 0 {
					return ctrl.Result{RequeueAfter: requeue}, nil
				}
			}
			return ctrl.Result{}, nil
		}
	} else if !apierrors.IsNotFound(err) {
		// Error fetching secret (not NotFound)
		logger.Error(err, "unable to fetch secret")
		condition := SetErrorCondition(secretClaim, "FetchError", "Unable to fetch existing secret: "+err.Error())
		if err := UpdateStatus(ctx, r, secretClaim, condition); err != nil {
			logger.Error(err, "failed to update status for fetch error")
		}
		secretsTotal.WithLabelValues("error").Inc()
		reconcileDuration.Observe(time.Since(start).Seconds())
		return ClassifyError(err), err
	}
	// If NotFound or mode is Always, proceed with generation

	// Generate secret data (atomic - all or nothing)
	// When secret exists and rotation isn't due, pass existing data so
	// non-deterministic generators (random, password) reuse current values.
	allowedCopyNamespaces := secretClaim.Spec.Policy.AllowCopyFrom
	var generateArgs []map[string][]byte
	if secretExists && !rotationDue {
		generateArgs = append(generateArgs, existingSecret.Data)
	}
	secretData, err := GenerateSecretData(ctx, r.Client, r.Scheme, secretClaim, allowedCopyNamespaces, generateArgs...)
	if err != nil {
		logger.Error(err, "failed to generate secret data")
		r.Recorder.Event(secretClaim, corev1.EventTypeWarning, "GenerationFailed", err.Error())
		condition := SetErrorCondition(secretClaim, "GenerationFailed", err.Error())
		if err := UpdateStatus(ctx, r, secretClaim, condition); err != nil {
			logger.Error(err, "failed to update status for generation error")
		}
		secretsTotal.WithLabelValues("error").Inc()
		reconcileDuration.Observe(time.Since(start).Seconds())
		return ClassifyError(err), err
	}

	// Create or update the secret
	secret := &corev1.Secret{}
	secret.Name = secretClaim.Spec.SecretName
	secret.Namespace = secretClaim.Namespace
	secret.Type = secretClaim.Spec.SecretType
	secret.Data = secretData

	// Add management labels
	if secret.Labels == nil {
		secret.Labels = make(map[string]string)
	}
	secret.Labels["secretfactory.io/managed"] = "true"
	secret.Labels["secretfactory.io/claim-name"] = secretClaim.Name
	secret.Labels["secretfactory.io/claim-namespace"] = secretClaim.Namespace

	// Add annotations
	if secret.Annotations == nil {
		secret.Annotations = make(map[string]string)
	}
	secret.Annotations["secretfactory.io/controller-version"] = "v1alpha1"

	// Set immutable if specified
	if secretClaim.Spec.Immutable != nil && *secretClaim.Spec.Immutable {
		immutable := true
		secret.Immutable = &immutable
	}

	// Set owner reference so secret is deleted when claim is deleted
	if err := controllerutil.SetControllerReference(secretClaim, secret, r.Scheme); err != nil {
		logger.Error(err, "failed to set controller reference")
		condition := SetErrorCondition(secretClaim, "OwnerReferenceFailed", "Failed to set controller reference: "+err.Error())
		if err := UpdateStatus(ctx, r, secretClaim, condition); err != nil {
			logger.Error(err, "failed to update status for owner reference error")
		}
		secretsTotal.WithLabelValues("error").Inc()
		reconcileDuration.Observe(time.Since(start).Seconds())
		return ClassifyError(err), err
	}

	// Stamp rotation status on the in-memory claim BEFORE persisting,
	// so it's included in the single UpdateStatus call below.
	statusReason := ""
	statusMessage := ""
	clearRotationAnnotation := false
	if secretClaim.Spec.Rotation != nil && (rotationDue || !secretExists) {
		if secretClaim.Status.Rotation == nil {
			secretClaim.Status.Rotation = &secretfactoryv1alpha1.RotationStatus{}
		}
		now := metav1.Now()
		secretClaim.Status.Rotation.LastRotation = &now
		if rotationDue {
			secretClaim.Status.Rotation.RotationCount++
			statusReason = "SecretRotated"
			statusMessage = "Secret rotated successfully"
		}

		// Calculate and store next rotation time
		nextTime, err := rotation.NextRotationTime(secretClaim.Spec.Rotation, now.Time)
		if err == nil && !nextTime.IsZero() {
			secretClaim.Status.Rotation.NextRotation = &metav1.Time{Time: nextTime}
		}

		// Flag annotation for clearing after status is persisted
		if secretClaim.Annotations != nil {
			if _, ok := secretClaim.Annotations["secretfactory.io/rotate"]; ok {
				clearRotationAnnotation = true
			}
		}
	}

	// Create or update the secret based on initial fetch result
	// (avoids TOCTOU race from second fetch)
	if !secretExists {
		// Secret doesn't exist, create it
		if err := r.Create(ctx, secret); err != nil {
			logger.Error(err, "failed to create secret")
			condition := SetErrorCondition(secretClaim, "CreationFailed", "Failed to create secret: "+err.Error())
			if err := UpdateStatus(ctx, r, secretClaim, condition); err != nil {
				logger.Error(err, "failed to update status for creation error")
			}
			secretsTotal.WithLabelValues("error").Inc()
			reconcileDuration.Observe(time.Since(start).Seconds())
			return ClassifyError(err), err
		}
		logger.Info("secret created", "secretName", secret.Name)
		r.Recorder.Event(secretClaim, corev1.EventTypeNormal, "SecretCreated", "Created secret successfully")
		secretClaim.Status.SecretRef = &corev1.LocalObjectReference{Name: secretClaim.Spec.SecretName}
		if statusReason == "" {
			statusReason = "SecretCreated"
			statusMessage = "Secret created successfully"
		}
		condition := SetReadyCondition(secretClaim, metav1.ConditionTrue, statusReason, statusMessage)
		if err := UpdateStatus(ctx, r, secretClaim, condition); err != nil {
			logger.Error(err, "failed to update status after creation")
		}
		secretsTotal.WithLabelValues("created").Inc()
	} else {
		// Secret exists, check if we should update it
		if secretClaim.Spec.Policy.CreateMode == "Always" || rotationDue {
			// Skip update if data and labels haven't changed (prevents reconcile
			// loops when generators like random/password reuse existing values)
			labelsOK := existingSecret.Labels["secretfactory.io/managed"] == "true" &&
				existingSecret.Labels["secretfactory.io/claim-name"] == secretClaim.Name &&
				existingSecret.Labels["secretfactory.io/claim-namespace"] == secretClaim.Namespace
			if !rotationDue && labelsOK && secretDataEqual(existingSecret.Data, secretData) {
				logger.Info("secret data unchanged, skipping update", "secretName", existingSecret.Name)
				secretClaim.Status.SecretRef = &corev1.LocalObjectReference{Name: secretClaim.Spec.SecretName}
				condition := SetReadyCondition(secretClaim, metav1.ConditionTrue, "SecretUpToDate", "Secret is up to date")
				if err := UpdateStatus(ctx, r, secretClaim, condition); err != nil {
					logger.Error(err, "failed to update status for unchanged secret")
				}
				secretsTotal.WithLabelValues("skipped").Inc()
				reconcileDuration.Observe(time.Since(start).Seconds())
				return ctrl.Result{}, nil
			}

			// Mode is Always or rotation is due, update the secret
			existingSecret.Data = secretData
			existingSecret.Type = secretClaim.Spec.SecretType

			// Update labels on existing secret
			if existingSecret.Labels == nil {
				existingSecret.Labels = make(map[string]string)
			}
			existingSecret.Labels["secretfactory.io/managed"] = "true"
			existingSecret.Labels["secretfactory.io/claim-name"] = secretClaim.Name
			existingSecret.Labels["secretfactory.io/claim-namespace"] = secretClaim.Namespace

			// Update annotations on existing secret
			if existingSecret.Annotations == nil {
				existingSecret.Annotations = make(map[string]string)
			}
			existingSecret.Annotations["secretfactory.io/controller-version"] = "v1alpha1"

			if secretClaim.Spec.Immutable != nil && *secretClaim.Spec.Immutable {
				immutable := true
				existingSecret.Immutable = &immutable
			}
			if err := r.Update(ctx, existingSecret); err != nil {
				logger.Error(err, "failed to update secret")
				condition := SetErrorCondition(secretClaim, "UpdateFailed", "Failed to update secret: "+err.Error())
				if err := UpdateStatus(ctx, r, secretClaim, condition); err != nil {
					logger.Error(err, "failed to update status for update error")
				}
				secretsTotal.WithLabelValues("error").Inc()
				reconcileDuration.Observe(time.Since(start).Seconds())
				return ClassifyError(err), err
			}
			logger.Info("secret updated", "secretName", existingSecret.Name)
			secretClaim.Status.SecretRef = &corev1.LocalObjectReference{Name: secretClaim.Spec.SecretName}
			if statusReason == "" {
				statusReason = "SecretUpdated"
				statusMessage = "Secret updated successfully"
			}
			condition := SetReadyCondition(secretClaim, metav1.ConditionTrue, statusReason, statusMessage)
			if err := UpdateStatus(ctx, r, secretClaim, condition); err != nil {
				logger.Error(err, "failed to update status after update")
			}
			secretsTotal.WithLabelValues("updated").Inc()
		} else {
			// Secret exists but mode is not Always, skip update and emit config drift warning
			logger.Info("secret exists, ignoring updated generator config", "secretName", existingSecret.Name, "mode", secretClaim.Spec.Policy.CreateMode)
			r.Recorder.Event(secretClaim, corev1.EventTypeWarning, "ConfigDrift", "Secret exists, ignoring updated generator config")
			secretClaim.Status.SecretRef = &corev1.LocalObjectReference{Name: secretClaim.Spec.SecretName}
			condition := SetReadyCondition(secretClaim, metav1.ConditionTrue, "SecretExists", "Secret exists, ignoring updated generator config")
			if err := UpdateStatus(ctx, r, secretClaim, condition); err != nil {
				logger.Error(err, "failed to update status for config drift")
			}
			secretsTotal.WithLabelValues("skipped").Inc()
		}
	}

	// Emit rotation metrics and events (status was already persisted above)
	if rotationDue {
		rotationTotal.WithLabelValues(secretClaim.Name, secretClaim.Namespace).Inc()
		logger.Info("secret rotated", "rotationCount", secretClaim.Status.Rotation.RotationCount)
		r.Recorder.Event(secretClaim, corev1.EventTypeNormal, "SecretRotated", "Secret rotated successfully")
	}

	// Clear rotation trigger annotation after status is persisted
	if clearRotationAnnotation {
		delete(secretClaim.Annotations, "secretfactory.io/rotate")
		if err := r.Update(ctx, secretClaim); err != nil {
			logger.Error(err, "failed to remove rotation trigger annotation")
		}
	}

	logger.Info("reconciliation complete", "secretName", secretClaim.Spec.SecretName)
	reconcileDuration.Observe(time.Since(start).Seconds())

	// Schedule next rotation check
	if secretClaim.Spec.Rotation != nil {
		nextTime, _ := rotation.NextRotationTime(secretClaim.Spec.Rotation, time.Now())
		if !nextTime.IsZero() {
			requeue := time.Until(nextTime)
			if requeue < time.Minute {
				requeue = time.Minute // Minimum 1 minute between checks
			}
			return ctrl.Result{RequeueAfter: requeue}, nil
		}
	}

	return ctrl.Result{}, nil
}

// secretDataEqual returns true if both maps have the same keys with equal values.
func secretDataEqual(a, b map[string][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok || !bytes.Equal(va, vb) {
			return false
		}
	}
	return true
}

// SetupWithManager sets up the controller with the Manager.
func (r *SecretClaimReconciler) SetupWithManager(mgr ctrl.Manager) error {
	r.Recorder = mgr.GetEventRecorderFor("secretfactory-controller")
	return ctrl.NewControllerManagedBy(mgr).
		For(&secretfactoryv1alpha1.SecretClaim{}).
		Owns(&corev1.Secret{}).
		Complete(r)
}
