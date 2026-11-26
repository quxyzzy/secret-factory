package controller

import (
	"context"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
)

func newIndexedFakeClient(t *testing.T, objs ...client.Object) client.Client {
	t.Helper()
	scheme := newCtrlTestScheme(t)
	return fake.NewClientBuilder().
		WithScheme(scheme).
		WithIndex(&secretfactoryv1alpha1.SecretClaim{}, copySourcesIndexField, indexCopySources).
		WithIndex(&secretfactoryv1alpha1.SecretClaim{}, targetSecretIndexField, indexTargetSecret).
		WithObjects(objs...).
		Build()
}

func claimWithCopy(name, ns, srcNS, srcName string) *secretfactoryv1alpha1.SecretClaim {
	return &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: name,
			Keys: []secretfactoryv1alpha1.KeySpec{{
				Name: "k",
				Generator: &secretfactoryv1alpha1.GeneratorConfig{
					Copy: &secretfactoryv1alpha1.CopyGenerator{Namespace: srcNS, Name: srcName, Key: "v"},
				},
			}},
		},
	}
}

func claimPlain(name, ns, secretName string) *secretfactoryv1alpha1.SecretClaim {
	return &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: secretName,
			Keys: []secretfactoryv1alpha1.KeySpec{{
				Name:      "k",
				Generator: &secretfactoryv1alpha1.GeneratorConfig{Random: &secretfactoryv1alpha1.RandomGenerator{Length: 16, Encoding: "hex"}},
			}},
		},
	}
}

func claimWithClass(name, ns, className string) *secretfactoryv1alpha1.SecretClaim {
	return &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: name,
			Keys: []secretfactoryv1alpha1.KeySpec{{
				Name:        "k",
				SecretClass: &secretfactoryv1alpha1.SecretClassReference{Name: className},
			}},
		},
	}
}

func TestIndexCopySources(t *testing.T) {
	claim := claimWithCopy("claim-a", "tenant-a", "source-ns", "source-secret")
	require.Equal(t, []string{"source-ns/source-secret"}, indexCopySources(claim))

	classClaim := claimWithClass("claim-b", "tenant-b", "my-class")
	require.Equal(t, []string{"class:tenant-b/my-class"}, indexCopySources(classClaim))

	require.Nil(t, indexCopySources(&corev1.Secret{}))
}

func TestMapSourceSecretToClaims(t *testing.T) {
	claimA := claimWithCopy("claim-a", "tenant-a", "source-ns", "source-secret")
	claimB := claimWithCopy("claim-b", "tenant-b", "source-ns", "source-secret")
	unrelated := claimWithCopy("claim-c", "tenant-c", "other-ns", "other-secret")
	cl := newIndexedFakeClient(t, claimA, claimB, unrelated)

	mapper := mapSourceSecretToClaims(cl)
	requests := mapper(context.Background(), &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "source-secret", Namespace: "source-ns"},
	})

	got := make([]string, 0, len(requests))
	for _, r := range requests {
		got = append(got, r.Namespace+"/"+r.Name)
	}
	sort.Strings(got)
	require.Equal(t, []string{"tenant-a/claim-a", "tenant-b/claim-b"}, got)
}

func TestMapSourceSecretToClaims_NoMatch(t *testing.T) {
	cl := newIndexedFakeClient(t, claimWithCopy("claim-a", "tenant-a", "source-ns", "source-secret"))

	mapper := mapSourceSecretToClaims(cl)
	requests := mapper(context.Background(), &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "unrelated-secret", Namespace: "source-ns"},
	})
	require.Empty(t, requests)
}

func TestIndexTargetSecret(t *testing.T) {
	claim := claimPlain("claim-a", "tenant-a", "target-secret")
	require.Equal(t, []string{"tenant-a/target-secret"}, indexTargetSecret(claim))

	require.Nil(t, indexTargetSecret(&corev1.Secret{}))
}

func TestMapSourceSecretToClaims_TargetSecret(t *testing.T) {
	target := claimPlain("claim-a", "tenant-a", "t10")
	otherNS := claimPlain("claim-b", "tenant-b", "t10")
	otherName := claimPlain("claim-c", "tenant-a", "other")
	cl := newIndexedFakeClient(t, target, otherNS, otherName)

	mapper := mapSourceSecretToClaims(cl)
	requests := mapper(context.Background(), &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "t10", Namespace: "tenant-a"},
	})

	require.Len(t, requests, 1)
	require.Equal(t, "tenant-a", requests[0].Namespace)
	require.Equal(t, "claim-a", requests[0].Name)
}

func TestMapSourceSecretToClaims_UnionDeduped(t *testing.T) {
	// claimWithCopy("claim-a", ...) both copies from source-ns/source-secret AND
	// (since claimWithCopy sets SecretName=name) targets tenant-a/claim-a - so it
	// must appear exactly once when its own copy source fires.
	copyClaim := claimWithCopy("claim-a", "tenant-a", "source-ns", "source-secret")
	targetClaim := claimPlain("claim-d", "source-ns", "source-secret")
	cl := newIndexedFakeClient(t, copyClaim, targetClaim)

	mapper := mapSourceSecretToClaims(cl)
	requests := mapper(context.Background(), &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "source-secret", Namespace: "source-ns"},
	})

	got := make([]string, 0, len(requests))
	for _, r := range requests {
		got = append(got, r.Namespace+"/"+r.Name)
	}
	sort.Strings(got)
	// claim-a matches via copySourcesIndexField (its copy generator reads source-ns/source-secret);
	// claim-d matches via targetSecretIndexField (its own target secret is source-ns/source-secret).
	require.Equal(t, []string{"source-ns/claim-d", "tenant-a/claim-a"}, got)
}

func TestClaimHasBaoOrCopyKey_SecretClassBacked(t *testing.T) {
	baoClass := &secretfactoryv1alpha1.SecretClass{
		ObjectMeta: metav1.ObjectMeta{Name: "bao-class", Namespace: "tenant-a"},
		Spec: secretfactoryv1alpha1.SecretClassSpec{
			Generator: secretfactoryv1alpha1.GeneratorConfig{
				Bao: &secretfactoryv1alpha1.BaoGenerator{Path: "kv/data/tenant-a/x", Key: "v"},
			},
		},
	}
	randomClass := &secretfactoryv1alpha1.SecretClass{
		ObjectMeta: metav1.ObjectMeta{Name: "random-class", Namespace: "tenant-a"},
		Spec: secretfactoryv1alpha1.SecretClassSpec{
			Generator: secretfactoryv1alpha1.GeneratorConfig{
				Random: &secretfactoryv1alpha1.RandomGenerator{Length: 16, Encoding: "hex"},
			},
		},
	}
	cl := newIndexedFakeClient(t, baoClass, randomClass)

	require.True(t, claimHasBaoOrCopyKey(context.Background(), cl, claimWithClass("c", "tenant-a", "bao-class")))
	require.False(t, claimHasBaoOrCopyKey(context.Background(), cl, claimWithClass("c", "tenant-a", "random-class")))
}

func TestMapSecretClassToClaims(t *testing.T) {
	referencing := claimWithClass("claim-b", "tenant-b", "my-class")
	other := claimWithClass("claim-c", "tenant-b", "other-class")
	cl := newIndexedFakeClient(t, referencing, other)

	mapper := mapSecretClassToClaims(cl)
	requests := mapper(context.Background(), &secretfactoryv1alpha1.SecretClass{
		ObjectMeta: metav1.ObjectMeta{Name: "my-class", Namespace: "tenant-b"},
	})

	require.Len(t, requests, 1)
	require.Equal(t, "tenant-b", requests[0].Namespace)
	require.Equal(t, "claim-b", requests[0].Name)
}
