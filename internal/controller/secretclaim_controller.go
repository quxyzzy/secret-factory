package controller

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"reflect"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	"sigs.k8s.io/controller-runtime/pkg/source"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
	"github.com/quxyzzy/secret-factory/internal/bao"
	"github.com/quxyzzy/secret-factory/internal/config"
	"github.com/quxyzzy/secret-factory/internal/generator"
	"github.com/quxyzzy/secret-factory/internal/rotation"
)

// SecretClaimReconciler reconciles a SecretClaim object
type SecretClaimReconciler struct {
	client.Client
	Scheme     *runtime.Scheme
	Recorder   record.EventRecorder
	Config     *config.Config
	APIReader  client.Reader // uncached reader for copy generator + unlabeled-secret existence checks; falls back to Client if nil
	HTTPClient *http.Client  // used by dcrClient generator; defaults to a 10s no-redirect client if nil
}

//+kubebuilder:rbac:groups=secretfactory.io,resources=secretclaims,verbs=get;list;watch;update;patch
//+kubebuilder:rbac:groups=secretfactory.io,resources=secretclaims/status,verbs=get;update;patch
//+kubebuilder:rbac:groups=secretfactory.io,resources=secretclasses,verbs=get;list;watch
//+kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch;create;patch
//+kubebuilder:rbac:groups="",resources=events,verbs=create;patch
//+kubebuilder:rbac:groups=authentication.k8s.io,resources=tokenreviews,verbs=create
//+kubebuilder:rbac:groups=authorization.k8s.io,resources=subjectaccessreviews,verbs=create

// secretOwnership classifies a pre-existing target Secret relative to the claim
// that wants to manage it (8.5).
type secretOwnership int

const (
	ownedByClaim     secretOwnership = iota // metav1.IsControlledBy(secret, claim)
	adoptable                               // no controller owner, but managed labels match this claim
	ownedByOther                            // controller owner ref points elsewhere
	unmanagedForeign                        // no controller owner, labels don't match: a pre-existing plain Secret
)

func classifyOwnership(secret *corev1.Secret, claim *secretfactoryv1alpha1.SecretClaim) secretOwnership {
	if metav1.IsControlledBy(secret, claim) {
		return ownedByClaim
	}
	for _, ref := range secret.OwnerReferences {
		if ref.Controller != nil && *ref.Controller {
			return ownedByOther
		}
	}
	if secret.Labels["secretfactory.io/managed"] == "true" &&
		secret.Labels["secretfactory.io/claim-name"] == claim.Name &&
		secret.Labels["secretfactory.io/claim-namespace"] == claim.Namespace {
		return adoptable
	}
	return unmanagedForeign
}

// Reconcile implements the reconciliation loop for SecretClaim resources.
// It is invoked whenever a SecretClaim or its related Secrets change.
//
// NOTE for B9: terminal-error claims (reconcile.TerminalError) only recover
// when the spec or annotations change - resync-driven reconciles are expected
// to be filtered by the For() predicates (GenerationChanged/AnnotationChanged).
func (r *SecretClaimReconciler) Reconcile(ctx context.Context, req ctrl.Request) (result ctrl.Result, reconcileErr error) {
	logger := log.FromContext(ctx)
	start := time.Now()

	claim := &secretfactoryv1alpha1.SecretClaim{}
	if err := r.Get(ctx, req.NamespacedName, claim); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	orig := claim.DeepCopy() // pre-normalization; base for both the status patch and the annotation-clear patch
	previousReason := readyReason(claim)
	clearRotateAnnotation := false

	readyStatus := metav1.ConditionFalse
	reason := "GenerationFailed"
	message := "secret generation failed"

	defer func() {
		reconcileDuration.Observe(time.Since(start).Seconds())

		// Don't persist a rotation stamp/count for a reconcile that ultimately
		// failed (e.g. generation errored after stampRotation already ran) -
		// otherwise a failed rotation is recorded as done and skipped until
		// the next window.
		if reconcileErr != nil {
			claim.Status.Rotation = orig.Status.Rotation
		}

		setReadyCondition(claim, readyStatus, reason, message)
		if !reflect.DeepEqual(orig.Status, claim.Status) {
			if perr := r.Status().Patch(ctx, claim, client.MergeFrom(orig)); perr != nil {
				logger.Error(perr, "failed to patch SecretClaim status")
				reconcileErr = perr
				result = ctrl.Result{}
			}
		}

		if reason != previousReason {
			eventType := corev1.EventTypeNormal
			if readyStatus != metav1.ConditionTrue {
				eventType = corev1.EventTypeWarning
			}
			r.Recorder.Event(claim, eventType, reason, message)
		}

		if clearRotateAnnotation && reconcileErr == nil {
			// Diff against orig (pre-normalization) so only the annotation
			// removal is sent - never the normalized spec defaults, which a
			// real API server (unlike the fake client) would happily persist.
			target := orig.DeepCopy()
			delete(target.Annotations, "secretfactory.io/rotate")
			if perr := r.Patch(ctx, target, client.MergeFrom(orig)); perr != nil {
				logger.Error(perr, "failed to clear rotate annotation")
			}
		}
	}()

	NormalizeClaim(claim)

	if !r.Config.NamespaceAllowed(claim.Namespace) {
		reason, message = "NamespaceNotAllowed", "namespace not allowed by operator policy"
		return ctrl.Result{}, reconcile.TerminalError(fmt.Errorf("namespace %q not allowed by policy", claim.Namespace))
	}

	if err := rotation.Validate(claim.Spec.Rotation); err != nil {
		reason, message = "RotationInvalid", "rotation spec is invalid"
		rotationFailures.WithLabelValues(claim.Name, claim.Namespace, "invalid-spec").Inc()
		logger.Error(err, "rotation spec invalid")
		return ctrl.Result{}, reconcile.TerminalError(err)
	}

	// Existence check: the Secret cache is label-filtered to secretfactory.io/managed=true
	// (D3), so a pre-existing unlabeled Secret is invisible to it. Fall back to the
	// uncached APIReader on NotFound before concluding the secret doesn't exist.
	secretKey := types.NamespacedName{Name: claim.Spec.SecretName, Namespace: claim.Namespace}
	existingSecret := &corev1.Secret{}
	err := r.Get(ctx, secretKey, existingSecret)
	if apierrors.IsNotFound(err) {
		apiReader := r.APIReader
		if apiReader == nil {
			apiReader = r.Client
		}
		err = apiReader.Get(ctx, secretKey, existingSecret)
	}
	secretExists := err == nil
	if err != nil && !apierrors.IsNotFound(err) {
		reason, message = "SecretFetchFailed", "unable to fetch existing secret"
		secretsTotal.WithLabelValues("error").Inc()
		return ctrl.Result{}, err
	}

	// Rotation due/requested is needed by the ownership decision below (case 4).
	// The manual annotation forces a rotation even on a claim with no
	// spec.rotation configured (a one-off manual rotation).
	rotationDue := false
	manualRotate := false
	var nextRotationTime time.Time
	if claim.Spec.Rotation != nil {
		rotationDue, nextRotationTime = rotation.IsRotationDue(claim.Spec.Rotation, claim.Status.Rotation)
	}
	if ann, ok := claim.Annotations["secretfactory.io/rotate"]; ok && ann != "" {
		manualRotate = true
		clearRotateAnnotation = true
	}
	rotationDue = rotationDue || manualRotate

	if secretExists {
		switch classifyOwnership(existingSecret, claim) {
		case ownedByOther:
			reason, message = "SecretNotOwned", "secret is owned by another controller"
			secretsTotal.WithLabelValues("error").Inc()
			return ctrl.Result{}, reconcile.TerminalError(fmt.Errorf("secret %s/%s is controlled by another owner", claim.Namespace, claim.Spec.SecretName))
		case unmanagedForeign:
			if claim.Spec.Policy.CreateMode == "IfNotExists" && !rotationDue {
				readyStatus = metav1.ConditionTrue
				reason, message = "SecretExistsUnmanaged", "secret exists and is not managed by this claim"
				claim.Status.SecretRef = &corev1.LocalObjectReference{Name: claim.Spec.SecretName}
				secretsTotal.WithLabelValues("skipped").Inc()
				result = requeueForRotation(nextRotationTime)
				return result, nil
			}
			reason, message = "SecretNotOwned", "secret is not managed by this claim"
			secretsTotal.WithLabelValues("error").Inc()
			return ctrl.Result{}, reconcile.TerminalError(fmt.Errorf("secret %s/%s exists and is unmanaged", claim.Namespace, claim.Spec.SecretName))
		case adoptable:
			patchBase := client.MergeFrom(existingSecret.DeepCopy())
			if err := controllerutil.SetControllerReference(claim, existingSecret, r.Scheme); err != nil {
				reason, message = "OwnerReferenceFailed", "failed to adopt existing secret"
				secretsTotal.WithLabelValues("error").Inc()
				return ctrl.Result{}, reconcile.TerminalError(err)
			}
			if err := r.Patch(ctx, existingSecret, patchBase); err != nil {
				reason, message = "OwnerReferenceFailed", "failed to adopt existing secret"
				secretsTotal.WithLabelValues("error").Inc()
				return ctrl.Result{}, err
			}
		case ownedByClaim:
			// normal path
		}

		// A truly immutable Secret can never be written to again by the K8s API.
		if existingSecret.Immutable != nil && *existingSecret.Immutable {
			readyStatus = metav1.ConditionTrue
			reason, message = "Immutable", "secret is immutable, updates are blocked"
			claim.Status.SecretRef = &corev1.LocalObjectReference{Name: claim.Spec.SecretName}
			secretsTotal.WithLabelValues("skipped").Inc()
			return ctrl.Result{}, nil
		}
	}

	rotationReason, rotationMessage := stampRotation(claim, secretExists, rotationDue, manualRotate)

	if secretExists && claim.Spec.Policy.CreateMode == "IfNotExists" && !rotationDue {
		readyStatus = metav1.ConditionTrue
		reason, message = "SecretExists", "secret already exists, no action taken"
		claim.Status.SecretRef = &corev1.LocalObjectReference{Name: claim.Spec.SecretName}
		secretsTotal.WithLabelValues("skipped").Inc()
		result = requeueForRotation(nextRotationTime)
		return result, nil
	}

	if secretExists && existingSecret.Type != claim.Spec.SecretType {
		reason, message = "TypeChangeUnsupported", "secret type cannot be changed after creation"
		secretsTotal.WithLabelValues("error").Inc()
		return ctrl.Result{}, reconcile.TerminalError(fmt.Errorf("secret %s/%s: type change not supported", claim.Namespace, claim.Spec.SecretName))
	}

	reader := r.APIReader
	if reader == nil {
		reader = r.Client
	}
	httpClient := r.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	baoSession := bao.NewSession(r.Config.Bao)
	defer baoSession.Close(ctx)

	deps := generator.Deps{
		Reader:        reader,
		Bao:           baoSession,
		HTTP:          httpClient,
		Policy:        &r.Config.Policy,
		Namespace:     claim.Namespace,
		AllowCopyFrom: claim.Spec.Policy.AllowCopyFrom,
	}

	var existingData map[string][]byte
	if secretExists && !rotationDue {
		existingData = existingSecret.Data
	}
	secretData, genErr := GenerateSecretData(ctx, deps, r.Client, claim, existingData, rotationDue)
	if genErr != nil {
		terminal, genReason, genMessage := classifyGenerationError(genErr)
		reason, message = genReason, genMessage
		logger.Error(genErr, "failed to generate secret data")
		secretsTotal.WithLabelValues("error").Inc()
		if terminal {
			return ctrl.Result{}, reconcile.TerminalError(genErr)
		}
		return ctrl.Result{}, genErr
	}

	desiredLabels := map[string]string{}
	desiredAnnotations := map[string]string{}
	if md := claim.Spec.SecretMetadata; md != nil {
		for k, v := range md.Labels {
			desiredLabels[k] = v
		}
		for k, v := range md.Annotations {
			desiredAnnotations[k] = v
		}
	}
	desiredLabels["secretfactory.io/managed"] = "true"
	desiredLabels["secretfactory.io/claim-name"] = claim.Name
	desiredLabels["secretfactory.io/claim-namespace"] = claim.Namespace
	desiredAnnotations["secretfactory.io/controller-version"] = "v1alpha1"

	if !secretExists {
		secret := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name:        claim.Spec.SecretName,
				Namespace:   claim.Namespace,
				Labels:      desiredLabels,
				Annotations: desiredAnnotations,
			},
			Type: claim.Spec.SecretType,
			Data: secretData,
		}
		if claim.Spec.Immutable != nil && *claim.Spec.Immutable {
			immutable := true
			secret.Immutable = &immutable
		}
		if err := controllerutil.SetControllerReference(claim, secret, r.Scheme); err != nil {
			reason, message = "OwnerReferenceFailed", "failed to set controller reference"
			secretsTotal.WithLabelValues("error").Inc()
			return ctrl.Result{}, reconcile.TerminalError(err)
		}

		if err := r.Create(ctx, secret); err != nil {
			reason, message = "CreationFailed", "failed to create secret"
			secretsTotal.WithLabelValues("error").Inc()
			return ctrl.Result{}, err
		}

		logger.Info("secret created", "secretName", secret.Name)
		claim.Status.SecretRef = &corev1.LocalObjectReference{Name: claim.Spec.SecretName}
		readyStatus = metav1.ConditionTrue
		if rotationReason != "" {
			reason, message = rotationReason, rotationMessage
		} else {
			reason, message = "SecretCreated", "secret created successfully"
		}
		secretsTotal.WithLabelValues("created").Inc()
	} else {
		labelsOK := mapContains(existingSecret.Labels, desiredLabels)
		annotationsOK := mapContains(existingSecret.Annotations, desiredAnnotations)
		wantImmutable := claim.Spec.Immutable != nil && *claim.Spec.Immutable
		immutableOK := !wantImmutable || (existingSecret.Immutable != nil && *existingSecret.Immutable)

		if !rotationDue && labelsOK && annotationsOK && immutableOK && secretDataEqual(existingSecret.Data, secretData) {
			logger.Info("secret data unchanged, skipping update", "secretName", existingSecret.Name)
			claim.Status.SecretRef = &corev1.LocalObjectReference{Name: claim.Spec.SecretName}
			readyStatus = metav1.ConditionTrue
			reason, message = "SecretUpToDate", "secret is up to date"
			secretsTotal.WithLabelValues("skipped").Inc()
		} else {
			patchBase := client.MergeFrom(existingSecret.DeepCopy())
			existingSecret.Data = secretData
			if existingSecret.Labels == nil {
				existingSecret.Labels = make(map[string]string, len(desiredLabels))
			}
			for k, v := range desiredLabels {
				existingSecret.Labels[k] = v
			}
			if existingSecret.Annotations == nil {
				existingSecret.Annotations = make(map[string]string, len(desiredAnnotations))
			}
			for k, v := range desiredAnnotations {
				existingSecret.Annotations[k] = v
			}
			if claim.Spec.Immutable != nil && *claim.Spec.Immutable {
				immutable := true
				existingSecret.Immutable = &immutable
			}

			if err := r.Patch(ctx, existingSecret, patchBase); err != nil {
				reason, message = "UpdateFailed", "failed to update secret"
				secretsTotal.WithLabelValues("error").Inc()
				return ctrl.Result{}, err
			}

			logger.Info("secret updated", "secretName", existingSecret.Name)
			claim.Status.SecretRef = &corev1.LocalObjectReference{Name: claim.Spec.SecretName}
			readyStatus = metav1.ConditionTrue
			if rotationReason != "" {
				reason, message = rotationReason, rotationMessage
			} else {
				reason, message = "SecretUpdated", "secret updated successfully"
			}
			secretsTotal.WithLabelValues("updated").Inc()
		}
	}

	if rotationDue {
		rotationTotal.WithLabelValues(claim.Name, claim.Namespace).Inc()
		logger.Info("secret rotated", "rotationCount", claim.Status.Rotation.RotationCount)
	}

	logger.Info("reconciliation complete", "secretName", claim.Spec.SecretName)

	result = requeueForRotation(nextRotationTime)
	if claim.Spec.Policy.CreateMode == "Always" && claimHasBaoOrCopyKey(ctx, reader, claim) {
		refresh := r.Config.RefreshInterval
		if result.RequeueAfter == 0 || refresh < result.RequeueAfter {
			result.RequeueAfter = refresh
		}
	}
	return result, nil
}

// stampRotation applies the rotation stamping rules (8.7) to claim.Status.Rotation
// in place and returns the (reason, message) to surface on Ready if a rotation
// actually happened this reconcile. When the secret is new or rotation is due
// (including a manual "secretfactory.io/rotate" trigger, which forces a one-off
// rotation even without spec.rotation configured), it stamps LastRotation=now and
// increments RotationCount. When the secret already exists, rotation isn't due,
// but a configured rotation has never been stamped (NeedsStamp), it stamps a
// baseline LastRotation without rotating (A-M2: previously nil LastRotation meant
// "never rotates").
func stampRotation(claim *secretfactoryv1alpha1.SecretClaim, secretExists, rotationDue, manualRotate bool) (reason, message string) {
	hasSpec := claim.Spec.Rotation != nil
	if !hasSpec && !manualRotate {
		return "", ""
	}

	now := metav1.Now()
	switch {
	case !secretExists || rotationDue:
		if claim.Status.Rotation == nil {
			claim.Status.Rotation = &secretfactoryv1alpha1.RotationStatus{}
		}
		claim.Status.Rotation.LastRotation = &now
		if rotationDue {
			claim.Status.Rotation.RotationCount++
			reason, message = "SecretRotated", "secret rotated successfully"
		}
		if hasSpec {
			if next, err := rotation.NextRotationTime(claim.Spec.Rotation, now.Time); err == nil && !next.IsZero() {
				claim.Status.Rotation.NextRotation = &metav1.Time{Time: next}
			}
		}
	case hasSpec && rotation.NeedsStamp(claim.Status.Rotation):
		if claim.Status.Rotation == nil {
			claim.Status.Rotation = &secretfactoryv1alpha1.RotationStatus{}
		}
		claim.Status.Rotation.LastRotation = &now
		if next, err := rotation.NextRotationTime(claim.Spec.Rotation, now.Time); err == nil && !next.IsZero() {
			claim.Status.Rotation.NextRotation = &metav1.Time{Time: next}
		}
	}
	return reason, message
}

// claimHasBaoOrCopyKey reports whether claim has a bao or copy generator on any key
// (8.8), inline or SecretClass-backed (9-followup fix: the original version only
// checked inline generators, so Always-mode claims using a SecretClass-wrapped
// bao/copy key never got a refresh requeue). This only runs for Always-mode claims,
// so the extra per-SecretClass-key Get is bounded to that already-narrow path.
func claimHasBaoOrCopyKey(ctx context.Context, reader client.Reader, claim *secretfactoryv1alpha1.SecretClaim) bool {
	for i := range claim.Spec.Keys {
		key := &claim.Spec.Keys[i]
		if key.Generator != nil {
			if key.Generator.Bao != nil || key.Generator.Copy != nil {
				return true
			}
			continue
		}
		cfg, err := resolveGeneratorConfig(ctx, reader, key, claim.Namespace)
		if err != nil {
			continue // resolution failure already surfaced by GenerateSecretData above
		}
		if cfg.Bao != nil || cfg.Copy != nil {
			return true
		}
	}
	return false
}

// requeueForRotation returns the Result to schedule the next rotation check,
// with a 1-minute floor, or an empty Result if no rotation is scheduled.
func requeueForRotation(nextRotationTime time.Time) ctrl.Result {
	if nextRotationTime.IsZero() {
		return ctrl.Result{}
	}
	requeue := time.Until(nextRotationTime)
	if requeue < time.Minute {
		requeue = time.Minute
	}
	return ctrl.Result{RequeueAfter: requeue}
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

	if err := mgr.GetFieldIndexer().IndexField(context.Background(), &secretfactoryv1alpha1.SecretClaim{}, copySourcesIndexField, indexCopySources); err != nil {
		return fmt.Errorf("index %s: %w", copySourcesIndexField, err)
	}
	if err := mgr.GetFieldIndexer().IndexField(context.Background(), &secretfactoryv1alpha1.SecretClaim{}, targetSecretIndexField, indexTargetSecret); err != nil {
		return fmt.Errorf("index %s: %w", targetSecretIndexField, err)
	}

	ctrlOptions := controller.Options{
		MaxConcurrentReconciles: r.Config.MaxConcurrentReconciles,
		ReconciliationTimeout:   r.Config.ReconcileTimeout,
	}

	// The manager cache's Secret label selector applies to every informer for the
	// Secret GVK, metadata-only included, so unlabelled copy sources need their own
	// unfiltered cache. It only ever holds PartialObjectMetadata (no Secret data).
	sourceCache, err := cache.New(mgr.GetConfig(), cache.Options{Scheme: mgr.GetScheme(), Mapper: mgr.GetRESTMapper()})
	if err != nil {
		return fmt.Errorf("copy-source metadata cache: %w", err)
	}
	if err := mgr.Add(sourceCache); err != nil {
		return fmt.Errorf("add copy-source metadata cache: %w", err)
	}
	sourceMeta := &metav1.PartialObjectMetadata{}
	sourceMeta.SetGroupVersionKind(corev1.SchemeGroupVersion.WithKind("Secret"))

	return ctrl.NewControllerManagedBy(mgr).
		// Resync-driven reconciles (no spec/annotation change) are filtered here, so a
		// claim stuck in reconcile.TerminalError only recovers on a real spec/annotation
		// edit - see the Reconcile doc comment above for the corresponding rule (8.5/9.2).
		For(&secretfactoryv1alpha1.SecretClaim{}, builder.WithPredicates(predicate.Or(
			predicate.GenerationChangedPredicate{},
			predicate.AnnotationChangedPredicate{},
		))).
		Owns(&corev1.Secret{}).
		WatchesRawSource(source.Kind[client.Object](sourceCache, sourceMeta, handler.EnqueueRequestsFromMapFunc(mapSourceSecretToClaims(mgr.GetClient())))).
		Watches(&secretfactoryv1alpha1.SecretClass{}, handler.EnqueueRequestsFromMapFunc(mapSecretClassToClaims(mgr.GetClient()))).
		WithOptions(ctrlOptions).
		Complete(r)
}

// mapContains reports whether every key in want is present in have with the same value.
func mapContains(have, want map[string]string) bool {
	for k, v := range want {
		if hv, ok := have[k]; !ok || hv != v {
			return false
		}
	}
	return true
}
