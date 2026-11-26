package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
	"github.com/quxyzzy/secret-factory/internal/bao"
	"github.com/quxyzzy/secret-factory/internal/config"
	"github.com/quxyzzy/secret-factory/internal/generator"
	"github.com/stretchr/testify/require"
)

func newGenTestScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	require.NoError(t, secretfactoryv1alpha1.AddToScheme(scheme))
	require.NoError(t, corev1.AddToScheme(scheme))
	return scheme
}

func TestGenerateSecretDataBasic(t *testing.T) {
	fakeClient := fake.NewClientBuilder().WithScheme(newGenTestScheme(t)).Build()
	ctx := context.Background()

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "test-claim", Namespace: "default"},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "test-secret",
			Keys: []secretfactoryv1alpha1.KeySpec{
				{Name: "token", Generator: &secretfactoryv1alpha1.GeneratorConfig{
					Random: &secretfactoryv1alpha1.RandomGenerator{Length: 32, Encoding: "base64"},
				}},
			},
		},
	}

	deps := generator.Deps{Reader: fakeClient, Policy: &config.Policy{}, Namespace: "default"}
	data, err := GenerateSecretData(ctx, deps, fakeClient, claim, nil, false)
	require.NoError(t, err)
	require.Len(t, data, 1)
	require.NotEmpty(t, data["token"])
}

func TestGenerateSecretDataDuplicateKeyNames(t *testing.T) {
	fakeClient := fake.NewClientBuilder().WithScheme(newGenTestScheme(t)).Build()
	ctx := context.Background()

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "test-claim", Namespace: "default"},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "test-secret",
			Keys: []secretfactoryv1alpha1.KeySpec{
				{Name: "token", Generator: &secretfactoryv1alpha1.GeneratorConfig{Random: &secretfactoryv1alpha1.RandomGenerator{Length: 32, Encoding: "base64"}}},
				{Name: "token", Generator: &secretfactoryv1alpha1.GeneratorConfig{Random: &secretfactoryv1alpha1.RandomGenerator{Length: 16, Encoding: "hex"}}},
			},
		},
	}

	deps := generator.Deps{Reader: fakeClient, Policy: &config.Policy{}, Namespace: "default"}
	_, err := GenerateSecretData(ctx, deps, fakeClient, claim, nil, false)
	require.Error(t, err)
}

func TestGenerateSecretDataTemplateCycleDetection(t *testing.T) {
	fakeClient := fake.NewClientBuilder().WithScheme(newGenTestScheme(t)).Build()
	ctx := context.Background()

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "test-claim", Namespace: "default"},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "test-secret",
			Keys: []secretfactoryv1alpha1.KeySpec{
				{Name: "a", Generator: &secretfactoryv1alpha1.GeneratorConfig{Template: &secretfactoryv1alpha1.TemplateGenerator{Template: "{{.b}}"}}},
				{Name: "b", Generator: &secretfactoryv1alpha1.GeneratorConfig{Template: &secretfactoryv1alpha1.TemplateGenerator{Template: "{{.a}}"}}},
			},
		},
	}

	deps := generator.Deps{Reader: fakeClient, Policy: &config.Policy{}, Namespace: "default"}
	_, err := GenerateSecretData(ctx, deps, fakeClient, claim, nil, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "cycle detected")
}

func TestGenerateSecretData_SecretClassBacked_RandomReusedAcrossCalls(t *testing.T) {
	ctx := context.Background()
	scheme := newGenTestScheme(t)

	secretClass := &secretfactoryv1alpha1.SecretClass{
		ObjectMeta: metav1.ObjectMeta{Name: "random-class", Namespace: "default"},
		Spec: secretfactoryv1alpha1.SecretClassSpec{
			Generator: secretfactoryv1alpha1.GeneratorConfig{
				Random: &secretfactoryv1alpha1.RandomGenerator{Length: 32, Encoding: "base64"},
			},
		},
	}
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(secretClass).Build()

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "test-claim", Namespace: "default"},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "test-secret",
			Keys: []secretfactoryv1alpha1.KeySpec{
				{Name: "token", SecretClass: &secretfactoryv1alpha1.SecretClassReference{Name: "random-class"}},
			},
		},
	}

	deps := generator.Deps{Reader: fakeClient, Policy: &config.Policy{}, Namespace: "default"}

	first, err := GenerateSecretData(ctx, deps, fakeClient, claim, nil, false)
	require.NoError(t, err)
	require.NotEmpty(t, first["token"])

	second, err := GenerateSecretData(ctx, deps, fakeClient, claim, first, false)
	require.NoError(t, err)
	require.Equal(t, first["token"], second["token"])
}

func TestGenerateSecretData_SecretClass_CrossNamespaceRejected(t *testing.T) {
	ctx := context.Background()
	scheme := newGenTestScheme(t)

	// SecretClass only exists in a different namespace than the claim.
	secretClass := &secretfactoryv1alpha1.SecretClass{
		ObjectMeta: metav1.ObjectMeta{Name: "shared-class", Namespace: "other-ns"},
		Spec: secretfactoryv1alpha1.SecretClassSpec{
			Generator: secretfactoryv1alpha1.GeneratorConfig{
				Random: &secretfactoryv1alpha1.RandomGenerator{Length: 16, Encoding: "hex"},
			},
		},
	}
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(secretClass).Build()

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "test-claim", Namespace: "default"},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "test-secret",
			Keys: []secretfactoryv1alpha1.KeySpec{
				{Name: "token", SecretClass: &secretfactoryv1alpha1.SecretClassReference{Name: "shared-class"}},
			},
		},
	}

	deps := generator.Deps{Reader: fakeClient, Policy: &config.Policy{}, Namespace: "default"}
	_, err := GenerateSecretData(ctx, deps, fakeClient, claim, nil, false)
	require.Error(t, err)
	require.True(t, apierrors.IsNotFound(err), "expected a NotFound error since D4 only ever looks up the claim's own namespace, got: %v", err)
}

func TestGenerateSecretData_CrossNamespaceCopy_DeniedWithoutConfigPolicy(t *testing.T) {
	ctx := context.Background()
	scheme := newGenTestScheme(t)

	sourceSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "source", Namespace: "other-ns"},
		Data:       map[string][]byte{"val": []byte("v1")},
	}
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(sourceSecret).Build()

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "test-claim", Namespace: "default"},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "test-secret",
			Policy:     secretfactoryv1alpha1.PolicySpec{AllowCopyFrom: []string{"other-ns"}},
			Keys: []secretfactoryv1alpha1.KeySpec{
				{Name: "copied", Generator: &secretfactoryv1alpha1.GeneratorConfig{
					Copy: &secretfactoryv1alpha1.CopyGenerator{Namespace: "other-ns", Name: "source", Key: "val"},
				}},
			},
		},
	}

	// No config policy grants default/other-ns copy - claim's own allowCopyFrom must not widen it (S-C1).
	deps := generator.Deps{Reader: fakeClient, Policy: &config.Policy{}, Namespace: "default", AllowCopyFrom: claim.Spec.Policy.AllowCopyFrom}
	_, err := GenerateSecretData(ctx, deps, fakeClient, claim, nil, false)
	require.Error(t, err)
	require.ErrorIs(t, err, generator.ErrPolicyDenied)
}

func TestGenerateSecretData_CrossNamespaceCopy_AllowedWithConfigPolicy(t *testing.T) {
	ctx := context.Background()
	scheme := newGenTestScheme(t)

	sourceSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "source", Namespace: "other-ns"},
		Data:       map[string][]byte{"val": []byte("v1")},
	}
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(sourceSecret).Build()

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "test-claim", Namespace: "default"},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "test-secret",
			Keys: []secretfactoryv1alpha1.KeySpec{
				{Name: "copied", Generator: &secretfactoryv1alpha1.GeneratorConfig{
					Copy: &secretfactoryv1alpha1.CopyGenerator{Namespace: "other-ns", Name: "source", Key: "val"},
				}},
			},
		},
	}

	policy := &config.Policy{Copy: config.CopyPolicy{"default": {"other-ns"}}}
	deps := generator.Deps{Reader: fakeClient, Policy: policy, Namespace: "default"}
	data, err := GenerateSecretData(ctx, deps, fakeClient, claim, nil, false)
	require.NoError(t, err)
	require.Equal(t, "v1", string(data["copied"]))
}

func TestGenerateSecretData_TemplateOrderedAfterSecretClassResolvedKey(t *testing.T) {
	ctx := context.Background()
	scheme := newGenTestScheme(t)

	secretClass := &secretfactoryv1alpha1.SecretClass{
		ObjectMeta: metav1.ObjectMeta{Name: "user-class", Namespace: "default"},
		Spec: secretfactoryv1alpha1.SecretClassSpec{
			Generator: secretfactoryv1alpha1.GeneratorConfig{
				Random: &secretfactoryv1alpha1.RandomGenerator{Length: 8, Encoding: "hex"},
			},
		},
	}
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(secretClass).Build()

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "test-claim", Namespace: "default"},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "test-secret",
			Keys: []secretfactoryv1alpha1.KeySpec{
				{Name: "connection", Generator: &secretfactoryv1alpha1.GeneratorConfig{
					Template: &secretfactoryv1alpha1.TemplateGenerator{Template: "user={{.username}}"},
				}},
				{Name: "username", SecretClass: &secretfactoryv1alpha1.SecretClassReference{Name: "user-class"}},
			},
		},
	}

	deps := generator.Deps{Reader: fakeClient, Policy: &config.Policy{}, Namespace: "default"}
	data, err := GenerateSecretData(ctx, deps, fakeClient, claim, nil, false)
	require.NoError(t, err)
	require.Equal(t, "user="+string(data["username"]), string(data["connection"]))
}

func TestGenerateSecretData_DcrClientKey_ReusedWhenNotRotating(t *testing.T) {
	ctx := context.Background()
	scheme := newGenTestScheme(t)
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).Build()

	callCount := 0
	regSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"client_id": "should-not-be-called", "client_secret": "x"})
	}))
	defer regSrv.Close()

	policy := &config.Policy{Dcr: config.DcrPolicy{Providers: []config.DcrProvider{{
		Name:              "authentik",
		URL:               regSrv.URL,
		RegistrationPath:  "/register",
		TokenBaoPath:      "kv/data/authentik/dcr",
		TokenBaoKey:       "token",
		AllowedNamespaces: []string{"default"},
	}}}}

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "test-claim", Namespace: "default"},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "test-secret",
			Keys: []secretfactoryv1alpha1.KeySpec{
				{Name: "client", Generator: &secretfactoryv1alpha1.GeneratorConfig{
					DcrClient: &secretfactoryv1alpha1.DcrClientGenerator{Provider: "authentik", ClientName: "Test"},
				}},
			},
		},
	}

	deps := generator.Deps{Reader: fakeClient, Bao: bao.NewSession(config.BaoConfig{}), Policy: policy, Namespace: "default", HTTP: &http.Client{}}
	existing := map[string][]byte{"client": []byte(`{"client_id":"existing","client_secret":"existing-secret"}`)}

	data, err := GenerateSecretData(ctx, deps, fakeClient, claim, existing, false)
	require.NoError(t, err)
	require.Equal(t, existing["client"], data["client"])
	require.Equal(t, 0, callCount, "dcr provider must not be contacted when reusing an existing value")
}

// TestGenerateSecretData_AlwaysMode_ReuseInvariant proves that a mixed
// random+copy+template claim keeps the random value on every non-rotating
// call (Reusable) while copy/template values track their source, in both
// create modes - IfNotExists (fresh create then untouched) and Always
// (repeated non-rotating reconciles), since both funnel through this same
// function shape (existing map + rotating bool).
func TestGenerateSecretData_AlwaysMode_ReuseInvariant(t *testing.T) {
	ctx := context.Background()
	scheme := newGenTestScheme(t)

	sourceSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "ca-source", Namespace: "default"},
		Data:       map[string][]byte{"ca.crt": []byte("cert-v1")},
	}
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(sourceSecret).Build()

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "test-claim", Namespace: "default"},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "test-secret",
			Policy:     secretfactoryv1alpha1.PolicySpec{CreateMode: "Always"},
			Keys: []secretfactoryv1alpha1.KeySpec{
				{Name: "random_val", Generator: &secretfactoryv1alpha1.GeneratorConfig{
					Random: &secretfactoryv1alpha1.RandomGenerator{Length: 32, Encoding: "base64"},
				}},
				{Name: "copy_val", Generator: &secretfactoryv1alpha1.GeneratorConfig{
					Copy: &secretfactoryv1alpha1.CopyGenerator{Namespace: "default", Name: "ca-source", Key: "ca.crt"},
				}},
				{Name: "template_val", Generator: &secretfactoryv1alpha1.GeneratorConfig{
					Template: &secretfactoryv1alpha1.TemplateGenerator{Template: "{{.random_val}}:{{.copy_val}}"},
				}},
			},
		},
	}

	deps := generator.Deps{Reader: fakeClient, Policy: &config.Policy{}, Namespace: "default"}

	// Fresh create (IfNotExists path, or Always with no prior secret): existing=nil.
	first, err := GenerateSecretData(ctx, deps, fakeClient, claim, nil, false)
	require.NoError(t, err)
	require.Equal(t, "cert-v1", string(first["copy_val"]))
	require.Equal(t, string(first["random_val"])+":cert-v1", string(first["template_val"]))

	// Source changes, then two more non-rotating reconciles (Always mode).
	sourceSecret.Data["ca.crt"] = []byte("cert-v2")
	require.NoError(t, fakeClient.Update(ctx, sourceSecret))

	second, err := GenerateSecretData(ctx, deps, fakeClient, claim, first, false)
	require.NoError(t, err)
	require.Equal(t, first["random_val"], second["random_val"], "reusable random key must keep its value")
	require.Equal(t, "cert-v2", string(second["copy_val"]), "copy key must track its source")
	require.Equal(t, string(first["random_val"])+":cert-v2", string(second["template_val"]),
		"template must combine the reused random value with the fresh copy value, proving reuse actually feeds dependents")

	third, err := GenerateSecretData(ctx, deps, fakeClient, claim, second, false)
	require.NoError(t, err)
	require.Equal(t, first["random_val"], third["random_val"], "random key stays stable across repeated Always reconciles")
}

// TestReconcile_AlwaysMode_ReuseInvariant exercises the real 7.6 Reconcile call
// site (not GenerateSecretData directly): an Always-mode claim with random +
// copy + template keys, reconciled twice with the copy source changed in
// between. The random value in the actual target Secret must be unchanged and
// the copy/template values must track the new source.
func TestReconcile_AlwaysMode_ReuseInvariant(t *testing.T) {
	ctx := context.Background()
	scheme := newGenTestScheme(t)

	sourceSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "ca-source", Namespace: "default"},
		Data:       map[string][]byte{"ca.crt": []byte("cert-v1")},
	}
	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "always-claim", Namespace: "default"},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "always-secret",
			SecretType: corev1.SecretTypeOpaque,
			Policy:     secretfactoryv1alpha1.PolicySpec{CreateMode: "Always"},
			Keys: []secretfactoryv1alpha1.KeySpec{
				{Name: "random_val", Generator: &secretfactoryv1alpha1.GeneratorConfig{
					Random: &secretfactoryv1alpha1.RandomGenerator{Length: 32, Encoding: "base64"},
				}},
				{Name: "copy_val", Generator: &secretfactoryv1alpha1.GeneratorConfig{
					Copy: &secretfactoryv1alpha1.CopyGenerator{Namespace: "default", Name: "ca-source", Key: "ca.crt"},
				}},
				{Name: "template_val", Generator: &secretfactoryv1alpha1.GeneratorConfig{
					Template: &secretfactoryv1alpha1.TemplateGenerator{Template: "{{.random_val}}:{{.copy_val}}"},
				}},
			},
		},
	}

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(&secretfactoryv1alpha1.SecretClaim{}).
		WithObjects(claim, sourceSecret).
		Build()

	r := &SecretClaimReconciler{
		Client:   fakeClient,
		Scheme:   scheme,
		Recorder: &record.FakeRecorder{Events: make(chan string, 100)},
		Config:   &config.Config{},
	}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: "always-claim", Namespace: "default"}}

	_, err := r.Reconcile(ctx, req)
	require.NoError(t, err)

	firstSecret := &corev1.Secret{}
	require.NoError(t, fakeClient.Get(ctx, types.NamespacedName{Name: "always-secret", Namespace: "default"}, firstSecret))
	firstRandom := firstSecret.Data["random_val"]
	require.NotEmpty(t, firstRandom)
	require.Equal(t, "cert-v1", string(firstSecret.Data["copy_val"]))

	sourceSecret.Data["ca.crt"] = []byte("cert-v2")
	require.NoError(t, fakeClient.Update(ctx, sourceSecret))

	_, err = r.Reconcile(ctx, req)
	require.NoError(t, err)

	secondSecret := &corev1.Secret{}
	require.NoError(t, fakeClient.Get(ctx, types.NamespacedName{Name: "always-secret", Namespace: "default"}, secondSecret))
	require.Equal(t, firstRandom, secondSecret.Data["random_val"], "random must be unchanged across Always reconciles")
	require.Equal(t, "cert-v2", string(secondSecret.Data["copy_val"]), "copy must track its source")
	require.Equal(t, string(firstRandom)+":cert-v2", string(secondSecret.Data["template_val"]))
}

func TestGenerateSecretData_Rotating_ReusableKeysRegenerate(t *testing.T) {
	ctx := context.Background()
	scheme := newGenTestScheme(t)
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).Build()

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "test-claim", Namespace: "default"},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "test-secret",
			Keys: []secretfactoryv1alpha1.KeySpec{
				{Name: "token", Generator: &secretfactoryv1alpha1.GeneratorConfig{
					Random: &secretfactoryv1alpha1.RandomGenerator{Length: 32, Encoding: "base64"},
				}},
			},
		},
	}

	deps := generator.Deps{Reader: fakeClient, Policy: &config.Policy{}, Namespace: "default"}
	existing := map[string][]byte{"token": []byte("old-value-old-value-old-value12")}

	data, err := GenerateSecretData(ctx, deps, fakeClient, claim, existing, true)
	require.NoError(t, err)
	require.NotEqual(t, existing["token"], data["token"])
}

// buildTemplateGens builds a resolved generator set from a name->template map plus
// extra non-template (random) key names, for testing topoSortKeys/detectCycle
// directly without going through GenerateSecretData.
func buildTemplateGens(t *testing.T, templates map[string]string, plainNames ...string) ([]string, map[string]generator.Generator) {
	t.Helper()
	names := make([]string, 0, len(templates)+len(plainNames))
	gens := make(map[string]generator.Generator, len(templates)+len(plainNames))

	for name, tmpl := range templates {
		g, err := generator.New(&secretfactoryv1alpha1.GeneratorConfig{Template: &secretfactoryv1alpha1.TemplateGenerator{Template: tmpl}})
		require.NoError(t, err)
		gens[name] = g
		names = append(names, name)
	}
	for _, name := range plainNames {
		g, err := generator.New(&secretfactoryv1alpha1.GeneratorConfig{Random: &secretfactoryv1alpha1.RandomGenerator{Length: 8, Encoding: "hex"}})
		require.NoError(t, err)
		gens[name] = g
		names = append(names, name)
	}
	return names, gens
}

func TestTopoSortKeys_NoCycle(t *testing.T) {
	tests := []struct {
		name      string
		templates map[string]string
		plain     []string
		want      []string
	}{
		{
			name:  "no templates - alphabetical fallback",
			plain: []string{"b", "a"},
			want:  []string{"a", "b"},
		},
		{
			name:      "template depends on non-template",
			templates: map[string]string{"connection": "user={{.username}};pass={{.password}}"},
			plain:     []string{"username", "password"},
			want:      []string{"password", "username", "connection"},
		},
		{
			name:      "chain: a -> b -> c",
			templates: map[string]string{"c": "val={{.b}}", "b": "val={{.a}}"},
			plain:     []string{"a"},
			want:      []string{"a", "b", "c"},
		},
		{
			name: "diamond dependency (no cycle)",
			templates: map[string]string{
				"base":   "root",
				"left":   "{{.base}}_left",
				"right":  "{{.base}}_right",
				"merged": "{{.left}};{{.right}}",
			},
			want: []string{"base", "left", "right", "merged"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			names, gens := buildTemplateGens(t, tt.templates, tt.plain...)
			sorted, err := topoSortKeys(names, gens)
			require.NoError(t, err)
			require.Equal(t, tt.want, sorted)
		})
	}
}

func TestTopoSortKeys_CycleDetected(t *testing.T) {
	tests := []struct {
		name      string
		templates map[string]string
		plain     []string
	}{
		{
			name:      "self-reference",
			templates: map[string]string{"username": "Hello {{.username}}"},
		},
		{
			name:      "spaced self-reference",
			templates: map[string]string{"username": "Hello {{ .username }}"},
		},
		{
			name:      "mutual cycle A -> B -> A",
			templates: map[string]string{"a": "{{.b}}", "b": "{{.a}}"},
		},
		{
			name:      "three-node cycle A -> B -> C -> A",
			templates: map[string]string{"a": "{{.b}}", "b": "{{.c}}", "c": "{{.a}}"},
		},
		{
			name:      "cycle with non-template keys",
			templates: map[string]string{"a": "{{.b}}", "b": "{{.a}}"},
			plain:     []string{"random_val"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			names, gens := buildTemplateGens(t, tt.templates, tt.plain...)
			_, err := topoSortKeys(names, gens)
			require.Error(t, err)
			require.Contains(t, err.Error(), "cycle detected")
			require.Contains(t, err.Error(), "->")
		})
	}
}

func TestTopoSortKeys_AlphabeticalDeterminism(t *testing.T) {
	// Non-alphabetical input order must not affect cycle-free detection or panic.
	names, gens := buildTemplateGens(t, map[string]string{
		"z_key": "value",
		"a_key": "{{.z_key}}",
		"m_key": "{{.a_key}}",
	})
	sorted, err := topoSortKeys(names, gens)
	require.NoError(t, err)
	require.Equal(t, []string{"z_key", "a_key", "m_key"}, sorted)
}

func TestGenerateSecretData_PasswordGeneratorWithTemplate(t *testing.T) {
	ctx := context.Background()
	scheme := newGenTestScheme(t)
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).Build()

	claim := &secretfactoryv1alpha1.SecretClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "test-claim", Namespace: "default"},
		Spec: secretfactoryv1alpha1.SecretClaimSpec{
			SecretName: "test-secret",
			Keys: []secretfactoryv1alpha1.KeySpec{
				{Name: "password", Generator: &secretfactoryv1alpha1.GeneratorConfig{
					Password: &secretfactoryv1alpha1.PasswordGenerator{Length: 16, IncludeUppercase: ptr.To(true), IncludeLowercase: ptr.To(true), IncludeNumbers: ptr.To(true)},
				}},
				{Name: "username", Generator: &secretfactoryv1alpha1.GeneratorConfig{
					Random: &secretfactoryv1alpha1.RandomGenerator{Length: 8, Encoding: "hex"},
				}},
				{Name: "connection", Generator: &secretfactoryv1alpha1.GeneratorConfig{
					Template: &secretfactoryv1alpha1.TemplateGenerator{Template: "user={{.username}};pass={{.password}}"},
				}},
			},
		},
	}

	deps := generator.Deps{Reader: fakeClient, Policy: &config.Policy{}, Namespace: "default"}
	data, err := GenerateSecretData(ctx, deps, fakeClient, claim, nil, false)
	require.NoError(t, err)
	require.Len(t, data, 3)
	require.NotEmpty(t, data["connection"])
}
