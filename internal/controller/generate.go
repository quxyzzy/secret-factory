package controller

import (
	"context"
	"fmt"
	"sort"

	"sigs.k8s.io/controller-runtime/pkg/client"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
	"github.com/quxyzzy/secret-factory/internal/generator"
)

// GenerateSecretData resolves every key of claim (inline generator or same-namespace
// SecretClass, fetched via reader per D4) into a concrete generator.Generator, orders
// them so template dependencies are generated first, and produces the secret data map.
// Reusable generators (random, password, dcrClient) keep their value from existing
// unless rotating is true, so Always-mode reconciles don't regenerate stable secrets.
func GenerateSecretData(
	ctx context.Context,
	deps generator.Deps,
	reader client.Reader,
	claim *secretfactoryv1alpha1.SecretClaim,
	existing map[string][]byte,
	rotating bool,
) (map[string][]byte, error) {
	seen := make(map[string]bool, len(claim.Spec.Keys))
	order := make([]string, 0, len(claim.Spec.Keys))
	gens := make(map[string]generator.Generator, len(claim.Spec.Keys))
	kinds := make(map[string]string, len(claim.Spec.Keys))

	for _, key := range claim.Spec.Keys {
		if seen[key.Name] {
			return nil, fmt.Errorf("duplicate key name: %q", key.Name)
		}
		seen[key.Name] = true

		cfg, err := resolveGeneratorConfig(ctx, reader, &key, claim.Namespace)
		if err != nil {
			return nil, fmt.Errorf("key %q: %w", key.Name, err)
		}

		g, err := generator.New(cfg)
		if err != nil {
			return nil, fmt.Errorf("key %q: %w", key.Name, err)
		}

		gens[key.Name] = g
		kinds[key.Name] = generatorKind(cfg)
		order = append(order, key.Name)
	}

	sortedNames, err := topoSortKeys(order, gens)
	if err != nil {
		return nil, err
	}

	data := make(map[string][]byte, len(sortedNames))
	values := make(map[string]string, len(sortedNames))

	for _, name := range sortedNames {
		g := gens[name]

		if g.Reusable() && !rotating {
			if val, ok := existing[name]; ok && len(val) > 0 {
				data[name] = val
				values[name] = string(val)
				continue
			}
		}

		val, err := g.Generate(ctx, deps, values)
		if err != nil {
			generatorErrors.WithLabelValues(kinds[name]).Inc()
			return nil, fmt.Errorf("key %q: %w", name, err)
		}
		data[name] = []byte(val)
		values[name] = val
	}

	return data, nil
}

// resolveGeneratorConfig returns the GeneratorConfig for a key, either inline or
// resolved from a SecretClass. SecretClass lookups are always scoped to the claim's
// own namespace (D4 is enforced by the API shape: SecretClassReference carries no
// namespace field), using reader rather than deps.Reader (which is the uncached
// reader reserved for the copy generator's cross-namespace Secret reads).
func resolveGeneratorConfig(ctx context.Context, reader client.Reader, key *secretfactoryv1alpha1.KeySpec, claimNamespace string) (*secretfactoryv1alpha1.GeneratorConfig, error) {
	if key.Generator != nil {
		return key.Generator, nil
	}
	if key.SecretClass == nil {
		return nil, fmt.Errorf("neither generator nor secretClass set")
	}

	var secretClass secretfactoryv1alpha1.SecretClass
	if err := reader.Get(ctx, client.ObjectKey{Name: key.SecretClass.Name, Namespace: claimNamespace}, &secretClass); err != nil {
		return nil, fmt.Errorf("get SecretClass %s/%s: %w", claimNamespace, key.SecretClass.Name, err)
	}

	// Return a copy so callers don't alias into the (possibly cached) object.
	genCopy := secretClass.Spec.Generator
	return &genCopy, nil
}

// topoSortKeys orders names so each generator's Dependencies() are emitted before it,
// using Kahn's algorithm over the resolved generator set. Non-dependent keys and ties
// are broken alphabetically for determinism.
func topoSortKeys(names []string, gens map[string]generator.Generator) ([]string, error) {
	keySet := make(map[string]bool, len(names))
	for _, n := range names {
		keySet[n] = true
	}

	deps := make(map[string][]string, len(names))
	for _, n := range names {
		for _, d := range gens[n].Dependencies() {
			if keySet[d] {
				deps[n] = append(deps[n], d)
			}
		}
	}

	if cyclePath, ok := detectCycle(names, deps); ok {
		return nil, fmt.Errorf("cycle detected: %s", cyclePath)
	}

	inDegree := make(map[string]int, len(names))
	adj := make(map[string][]string, len(names))
	for _, n := range names {
		inDegree[n] = 0
	}
	for n, depList := range deps {
		inDegree[n] += len(depList)
		for _, d := range depList {
			adj[d] = append(adj[d], n)
		}
	}

	var queue []string
	for _, n := range names {
		if inDegree[n] == 0 {
			queue = append(queue, n)
		}
	}
	sort.Strings(queue)

	sorted := make([]string, 0, len(names))
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		sorted = append(sorted, n)

		neighbors := append([]string(nil), adj[n]...)
		sort.Strings(neighbors)
		for _, neighbor := range neighbors {
			inDegree[neighbor]--
			if inDegree[neighbor] == 0 {
				queue = append(queue, neighbor)
				sort.Strings(queue)
			}
		}
	}

	if len(sorted) != len(names) {
		return nil, fmt.Errorf("cycle detected: dependency graph has a cycle")
	}
	return sorted, nil
}

// detectCycle runs DFS over the resolved dependency graph, processing keys in
// alphabetical order for a deterministic error path.
func detectCycle(names []string, deps map[string][]string) (string, bool) {
	sortedNames := append([]string(nil), names...)
	sort.Strings(sortedNames)

	visited := make(map[string]bool, len(names))
	recStack := make(map[string]bool, len(names))

	var dfs func(node string) (string, bool)
	dfs = func(node string) (string, bool) {
		visited[node] = true
		recStack[node] = true

		depList := append([]string(nil), deps[node]...)
		sort.Strings(depList)
		for _, neighbor := range depList {
			if !visited[neighbor] {
				if path, found := dfs(neighbor); found {
					return node + " -> " + path, true
				}
			} else if recStack[neighbor] {
				return node + " -> " + neighbor, true
			}
		}

		recStack[node] = false
		return "", false
	}

	for _, n := range sortedNames {
		if !visited[n] {
			if path, found := dfs(n); found {
				return path, true
			}
		}
	}
	return "", false
}

// generatorKind returns the metric label for a resolved key's generator kind,
// matching the pre-B7 label values (random, password, template, copy, bao, dcrClient).
func generatorKind(cfg *secretfactoryv1alpha1.GeneratorConfig) string {
	switch {
	case cfg.Random != nil:
		return "random"
	case cfg.Password != nil:
		return "password"
	case cfg.Template != nil:
		return "template"
	case cfg.Copy != nil:
		return "copy"
	case cfg.Bao != nil:
		return "bao"
	case cfg.DcrClient != nil:
		return "dcrClient"
	default:
		return "unknown"
	}
}
