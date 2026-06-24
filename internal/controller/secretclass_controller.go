package controller

import (
	"context"

	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
)

// SecretClassReconciler reconciles a SecretClass object
type SecretClassReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

//+kubebuilder:rbac:groups=secretfactory.io,resources=secretclasses,verbs=get;list;watch
//+kubebuilder:rbac:groups=secretfactory.io,resources=secretclasses/status,verbs=get;update;patch

// Reconcile implements the reconciliation loop for SecretClass resources.
func (r *SecretClassReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var secretClass secretfactoryv1alpha1.SecretClass
	if err := r.Get(ctx, req.NamespacedName, &secretClass); err != nil {
		if errors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		logger.Error(err, "unable to fetch SecretClass")
		return ctrl.Result{}, err
	}

	// Phase 1: SecretClass is read-only, no reconciliation logic needed
	// Validation happens at SecretClaim generation time
	logger.Info("SecretClass resource found", "name", secretClass.Name, "namespace", secretClass.Namespace)

	return ctrl.Result{}, nil
}

// SetupWithManager sets up the controller with the Manager.
func (r *SecretClassReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&secretfactoryv1alpha1.SecretClass{}).
		Complete(r)
}
