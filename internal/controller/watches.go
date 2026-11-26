package controller

import (
	"context"

	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
)

// copySourcesIndexField indexes each SecretClaim by the external references its keys
// need to react to: copy generator sources ("<ns>/<name>") and same-namespace
// SecretClass refs ("class:<ns>/<name>", D4). One field carries both so a single
// index serves the Secret watch (9.2) and the SecretClass watch (9.4).
const copySourcesIndexField = "spec.copySources"

// indexCopySources is the IndexerFunc registered for copySourcesIndexField.
func indexCopySources(obj client.Object) []string {
	claim, ok := obj.(*secretfactoryv1alpha1.SecretClaim)
	if !ok {
		return nil
	}
	var out []string
	for _, key := range claim.Spec.Keys {
		if key.Generator != nil && key.Generator.Copy != nil {
			out = append(out, key.Generator.Copy.Namespace+"/"+key.Generator.Copy.Name)
		}
		if key.SecretClass != nil {
			out = append(out, "class:"+claim.Namespace+"/"+key.SecretClass.Name)
		}
	}
	return out
}

// targetSecretIndexField indexes each SecretClaim by the namespace/name of the target
// Secret it manages (spec.secretName, same namespace as the claim). This lets a Secret
// create/delete event reach the owning claim even when the claim has no controller
// ownerRef on it yet (unmanaged Secret migrated to a claim, still Ready=False
// SecretNotOwned) or has lost it (owned Secret deleted out of band - Owns() also
// catches this via the manager cache, but the target index covers both cases through
// the same unfiltered metadata watch).
const targetSecretIndexField = "spec.targetSecret"

// indexTargetSecret is the IndexerFunc registered for targetSecretIndexField.
func indexTargetSecret(obj client.Object) []string {
	claim, ok := obj.(*secretfactoryv1alpha1.SecretClaim)
	if !ok || claim.Spec.SecretName == "" {
		return nil
	}
	return []string{claim.Namespace + "/" + claim.Spec.SecretName}
}

// mapSourceSecretToClaims enqueues every SecretClaim that needs to react to a change
// on obj: either a copy generator source (copySourcesIndexField) or the claim's own
// target Secret (targetSecretIndexField, e.g. an unmanaged Secret being replaced by a
// migrated claim, or an owned Secret deleted out of band). obj arrives as metadata-only
// (9.2 WatchesMetadata, concretely *metav1.PartialObjectMetadata), so only
// GetNamespace/GetName are used. Results are deduped by namespaced name.
func mapSourceSecretToClaims(reader client.Reader) func(ctx context.Context, obj client.Object) []reconcile.Request {
	return func(ctx context.Context, obj client.Object) []reconcile.Request {
		key := obj.GetNamespace() + "/" + obj.GetName()

		var copyClaims secretfactoryv1alpha1.SecretClaimList
		if err := reader.List(ctx, &copyClaims, client.MatchingFields{copySourcesIndexField: key}); err != nil {
			log.FromContext(ctx).Error(err, "failed to list SecretClaims for copy source", "secret", key)
			return nil
		}

		var targetClaims secretfactoryv1alpha1.SecretClaimList
		if err := reader.List(ctx, &targetClaims, client.MatchingFields{targetSecretIndexField: key}); err != nil {
			log.FromContext(ctx).Error(err, "failed to list SecretClaims for target secret", "secret", key)
			return nil
		}

		seen := make(map[types.NamespacedName]bool, len(copyClaims.Items)+len(targetClaims.Items))
		var claims []secretfactoryv1alpha1.SecretClaim
		for _, list := range [][]secretfactoryv1alpha1.SecretClaim{copyClaims.Items, targetClaims.Items} {
			for _, c := range list {
				key := types.NamespacedName{Name: c.Name, Namespace: c.Namespace}
				if seen[key] {
					continue
				}
				seen[key] = true
				claims = append(claims, c)
			}
		}
		return requestsFor(claims)
	}
}

// mapSecretClassToClaims enqueues every SecretClaim in the same namespace referencing
// the changed SecretClass (D4: refs are always same-namespace).
func mapSecretClassToClaims(reader client.Reader) func(ctx context.Context, obj client.Object) []reconcile.Request {
	return func(ctx context.Context, obj client.Object) []reconcile.Request {
		key := "class:" + obj.GetNamespace() + "/" + obj.GetName()

		var claims secretfactoryv1alpha1.SecretClaimList
		if err := reader.List(ctx, &claims, client.MatchingFields{copySourcesIndexField: key}); err != nil {
			log.FromContext(ctx).Error(err, "failed to list SecretClaims for SecretClass", "secretClass", key)
			return nil
		}
		return requestsFor(claims.Items)
	}
}

func requestsFor(claims []secretfactoryv1alpha1.SecretClaim) []reconcile.Request {
	requests := make([]reconcile.Request, 0, len(claims))
	for _, c := range claims {
		requests = append(requests, reconcile.Request{
			NamespacedName: types.NamespacedName{Name: c.Name, Namespace: c.Namespace},
		})
	}
	return requests
}
