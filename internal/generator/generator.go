package generator

import (
	"context"
	"fmt"
	"net/http"

	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
	"github.com/quxyzzy/secret-factory/internal/bao"
	"github.com/quxyzzy/secret-factory/internal/config"
)

// Deps carries everything a Generator needs to produce a value, shared
// across all keys of a single reconcile.
type Deps struct {
	Reader        client.Reader // uncached API reader (copy)
	Bao           *bao.Session  // shared per reconcile
	HTTP          *http.Client  // Timeout 10s, CheckRedirect returns http.ErrUseLastResponse
	Policy        *config.Policy
	Namespace     string   // claim namespace
	AllowCopyFrom []string // claim-side narrowing list (may be empty = no narrowing)
}

// Generator produces a single key's value.
type Generator interface {
	Generate(ctx context.Context, deps Deps, values map[string]string) (string, error)
	// Reusable reports whether an existing value should be kept instead of
	// regenerating, when not rotating (true for random, password, dcrClient).
	Reusable() bool
	// Dependencies returns the other key names this generator's output
	// references (template only); nil for every other generator kind.
	Dependencies() []string
}

// New builds the Generator for cfg. Exactly one field of cfg must be set.
func New(cfg *v1alpha1.GeneratorConfig) (Generator, error) {
	if cfg == nil {
		return nil, fmt.Errorf("generator config is nil")
	}

	var g Generator
	count := 0
	if cfg.Random != nil {
		count++
		g = randomAdapter{cfg.Random}
	}
	if cfg.Password != nil {
		count++
		g = passwordAdapter{cfg.Password}
	}
	if cfg.Template != nil {
		count++
		deps, derr := TemplateDependencies(cfg.Template.Template)
		if derr != nil {
			return nil, fmt.Errorf("template: %w", derr)
		}
		g = templateAdapter{spec: cfg.Template, deps: deps}
	}
	if cfg.Copy != nil {
		count++
		g = copyAdapter{cfg.Copy}
	}
	if cfg.Bao != nil {
		count++
		g = baoAdapter{cfg.Bao}
	}
	if cfg.DcrClient != nil {
		count++
		g = dcrAdapter{cfg.DcrClient}
	}

	if count != 1 {
		return nil, fmt.Errorf("generator config must set exactly one field, got %d", count)
	}
	return g, nil
}

type randomAdapter struct{ spec *v1alpha1.RandomGenerator }

func (a randomAdapter) Generate(_ context.Context, _ Deps, _ map[string]string) (string, error) {
	return GenerateRandom(a.spec)
}
func (randomAdapter) Reusable() bool         { return true }
func (randomAdapter) Dependencies() []string { return nil }

type passwordAdapter struct{ spec *v1alpha1.PasswordGenerator }

func (a passwordAdapter) Generate(_ context.Context, _ Deps, _ map[string]string) (string, error) {
	return GeneratePassword(a.spec)
}
func (passwordAdapter) Reusable() bool         { return true }
func (passwordAdapter) Dependencies() []string { return nil }

type templateAdapter struct {
	spec *v1alpha1.TemplateGenerator
	deps []string // computed once in New, so a bad template fails before any other key runs
}

func (a templateAdapter) Generate(_ context.Context, _ Deps, values map[string]string) (string, error) {
	return GenerateTemplate(a.spec.Template, values)
}
func (templateAdapter) Reusable() bool           { return false }
func (a templateAdapter) Dependencies() []string { return a.deps }

type copyAdapter struct{ spec *v1alpha1.CopyGenerator }

func (a copyAdapter) Generate(ctx context.Context, deps Deps, _ map[string]string) (string, error) {
	return GenerateCopy(ctx, deps, a.spec)
}
func (copyAdapter) Reusable() bool         { return false }
func (copyAdapter) Dependencies() []string { return nil }

type baoAdapter struct{ spec *v1alpha1.BaoGenerator }

func (a baoAdapter) Generate(ctx context.Context, deps Deps, _ map[string]string) (string, error) {
	return GenerateBao(ctx, deps.Bao, deps.Policy, deps.Namespace, a.spec)
}
func (baoAdapter) Reusable() bool         { return false }
func (baoAdapter) Dependencies() []string { return nil }

type dcrAdapter struct{ spec *v1alpha1.DcrClientGenerator }

func (a dcrAdapter) Generate(ctx context.Context, deps Deps, _ map[string]string) (string, error) {
	return GenerateDcrClient(ctx, deps, a.spec)
}
func (dcrAdapter) Reusable() bool         { return true }
func (dcrAdapter) Dependencies() []string { return nil }
