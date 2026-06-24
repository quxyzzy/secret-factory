package generator

import (
	"bytes"
	"fmt"
	"regexp"
	"sort"
	"text/template"

	"github.com/quxyzzy/secret-factory/api/v1alpha1"
)

// GenerateTemplate processes a template string with the given context values.
// It replaces {{.KeyName}} placeholders with values from the context map.
// Returns error if template references undefined keys or has invalid syntax.
func GenerateTemplate(templateStr string, context map[string]string) (string, error) {
	if templateStr == "" {
		return "", fmt.Errorf("template string cannot be empty")
	}

	// First, verify that all referenced variables exist in the context
	requiredVars := extractTemplateDependencies(templateStr)
	for _, varName := range requiredVars {
		if _, ok := context[varName]; !ok {
			return "", fmt.Errorf("undefined variable: %s", varName)
		}
	}

	// Parse the template
	tmpl, err := template.New("").Parse(templateStr)
	if err != nil {
		return "", fmt.Errorf("invalid template syntax: %w", err)
	}

	// Execute the template with the map directly
	var buf bytes.Buffer
	err = tmpl.Execute(&buf, context)
	if err != nil {
		return "", fmt.Errorf("template execution error: %w", err)
	}

	return buf.String(), nil
}

// DetectTemplateCycle analyzes the dependency graph of template generators
// and detects cycles using depth-first search.
// Returns error with cycle path if found (e.g., "cycle detected: A -> B -> C -> A").
// Processes keys in alphabetical order for determinism.
func DetectTemplateCycle(keys []v1alpha1.KeySpec) error {
	// Build a map of key names to their dependencies
	dependencies := make(map[string][]string)

	// Sort keys by name for deterministic processing
	sortedKeys := make([]v1alpha1.KeySpec, len(keys))
	copy(sortedKeys, keys)
	sort.Slice(sortedKeys, func(i, j int) bool {
		return sortedKeys[i].Name < sortedKeys[j].Name
	})

	// Extract template dependencies for each key
	for _, key := range sortedKeys {
		if key.Generator != nil && key.Generator.Template != nil {
			deps := extractTemplateDependencies(key.Generator.Template.Template)
			dependencies[key.Name] = deps
		} else {
			dependencies[key.Name] = []string{}
		}
	}

	// DFS-based cycle detection
	visited := make(map[string]bool)
	recStack := make(map[string]bool) // recursion stack for cycle detection

	for _, key := range sortedKeys {
		if !visited[key.Name] {
			hasCycle, path := dfs(key.Name, dependencies, visited, recStack)
			if hasCycle {
				return fmt.Errorf("cycle detected: %s", path)
			}
		}
	}

	return nil
}

// extractTemplateDependencies extracts all {{.KeyName}} references from a template string.
func extractTemplateDependencies(templateStr string) []string {
	// Regex to match {{.KeyName}} patterns
	// Matches {{.FieldName}} where FieldName is alphanumeric and underscore
	re := regexp.MustCompile(`\{\{\s*\.([a-zA-Z_][a-zA-Z0-9_]*)\s*\}\}`)
	matches := re.FindAllStringSubmatch(templateStr, -1)

	deps := make([]string, 0, len(matches))
	seenDeps := make(map[string]bool)

	for _, match := range matches {
		if len(match) > 1 {
			depName := match[1]
			if !seenDeps[depName] {
				deps = append(deps, depName)
				seenDeps[depName] = true
			}
		}
	}

	// Sort for deterministic ordering
	sort.Strings(deps)
	return deps
}

// dfs performs depth-first search to detect cycles in the dependency graph.
// Returns (true, path) if cycle detected, (false, "") otherwise.
func dfs(node string, dependencies map[string][]string, visited, recStack map[string]bool) (bool, string) {
	visited[node] = true
	recStack[node] = true

	for _, neighbor := range dependencies[node] {
		if !visited[neighbor] {
			hasCycle, path := dfs(neighbor, dependencies, visited, recStack)
			if hasCycle {
				return true, node + " -> " + path
			}
		} else if recStack[neighbor] {
			// Back edge found - cycle detected
			return true, node + " -> " + neighbor
		}
	}

	recStack[node] = false
	return false, ""
}

// TopologicalSort returns keys ordered so that dependencies are processed before dependents.
// Non-template keys have no dependencies and appear first.
func TopologicalSort(keys []v1alpha1.KeySpec) ([]v1alpha1.KeySpec, error) {
	keySet := make(map[string]bool)
	keyMap := make(map[string]v1alpha1.KeySpec)
	deps := make(map[string][]string)

	for _, key := range keys {
		keySet[key.Name] = true
		keyMap[key.Name] = key
		if key.Generator != nil && key.Generator.Template != nil {
			deps[key.Name] = extractTemplateDependencies(key.Generator.Template.Template)
		}
	}

	// Kahn's algorithm
	// inDegree[X] = number of dependencies X has that are also keys in this claim
	inDegree := make(map[string]int)
	// reverse adjacency: if A depends on B, then adj[B] contains A
	adj := make(map[string][]string)

	for _, key := range keys {
		inDegree[key.Name] = 0
	}
	for name, depList := range deps {
		for _, dep := range depList {
			if keySet[dep] {
				inDegree[name]++
				adj[dep] = append(adj[dep], name)
			}
		}
	}

	// Start with keys that have no dependencies (inDegree == 0)
	var queue []string
	for _, key := range keys {
		if inDegree[key.Name] == 0 {
			queue = append(queue, key.Name)
		}
	}
	// Sort the initial queue for determinism
	sort.Strings(queue)

	var sorted []v1alpha1.KeySpec
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		sorted = append(sorted, keyMap[name])

		// Process neighbors in sorted order for determinism
		neighbors := adj[name]
		sort.Strings(neighbors)
		for _, neighbor := range neighbors {
			inDegree[neighbor]--
			if inDegree[neighbor] == 0 {
				queue = append(queue, neighbor)
			}
		}
	}

	if len(sorted) != len(keys) {
		return nil, fmt.Errorf("topological sort failed: cycle detected")
	}

	return sorted, nil
}
