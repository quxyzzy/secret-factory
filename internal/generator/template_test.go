package generator

import (
	"strings"
	"testing"

	"github.com/quxyzzy/secret-factory/api/v1alpha1"
	"k8s.io/utils/ptr"
)

// TestGenerateTemplateSimpleVariable tests simple variable substitution
func TestGenerateTemplateSimpleVariable(t *testing.T) {
	tests := []struct {
		name          string
		template      string
		context       map[string]string
		wantResult    string
		wantError     bool
		errorContains string
	}{
		{
			name:       "simple variable substitution",
			template:   "Hello {{.name}}",
			context:    map[string]string{"name": "World"},
			wantResult: "Hello World",
			wantError:  false,
		},
		{
			name:       "variable at start",
			template:   "{{.prefix}}_suffix",
			context:    map[string]string{"prefix": "my"},
			wantResult: "my_suffix",
			wantError:  false,
		},
		{
			name:       "variable at end",
			template:   "prefix_{{.suffix}}",
			context:    map[string]string{"suffix": "my"},
			wantResult: "prefix_my",
			wantError:  false,
		},
		{
			name:       "no variables",
			template:   "static text",
			context:    map[string]string{},
			wantResult: "static text",
			wantError:  false,
		},
		{
			name:       "spaced variable substitution",
			template:   "Hello {{ .name }}",
			context:    map[string]string{"name": "World"},
			wantResult: "Hello World",
			wantError:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := GenerateTemplate(tt.template, tt.context)
			if (err != nil) != tt.wantError {
				t.Fatalf("GenerateTemplate() error = %v, wantError = %v", err, tt.wantError)
			}
			if tt.wantError && tt.errorContains != "" && !strings.Contains(err.Error(), tt.errorContains) {
				t.Fatalf("GenerateTemplate() error = %v, want error containing %q", err, tt.errorContains)
			}
			if result != tt.wantResult {
				t.Errorf("GenerateTemplate() got %q, want %q", result, tt.wantResult)
			}
		})
	}
}

// TestGenerateTemplateMultipleVariables tests multiple variables in one template
func TestGenerateTemplateMultipleVariables(t *testing.T) {
	tests := []struct {
		name       string
		template   string
		context    map[string]string
		wantResult string
		wantError  bool
	}{
		{
			name:       "two variables",
			template:   "{{.user}}:{{.password}}",
			context:    map[string]string{"user": "admin", "password": "secret"},
			wantResult: "admin:secret",
			wantError:  false,
		},
		{
			name:       "three variables",
			template:   "{{.protocol}}://{{.host}}:{{.port}}",
			context:    map[string]string{"protocol": "https", "host": "example.com", "port": "8443"},
			wantResult: "https://example.com:8443",
			wantError:  false,
		},
		{
			name:       "repeated variable",
			template:   "{{.token}} {{.token}}",
			context:    map[string]string{"token": "abc123"},
			wantResult: "abc123 abc123",
			wantError:  false,
		},
		{
			name:     "complex URL format",
			template: "postgresql://{{.user}}:{{.pass}}@{{.host}}:{{.port}}/{{.db}}",
			context: map[string]string{
				"user": "postgres",
				"pass": "p@ssw0rd",
				"host": "db.example.com",
				"port": "5432",
				"db":   "myapp",
			},
			wantResult: "postgresql://postgres:p@ssw0rd@db.example.com:5432/myapp",
			wantError:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := GenerateTemplate(tt.template, tt.context)
			if (err != nil) != tt.wantError {
				t.Fatalf("GenerateTemplate() error = %v, wantError = %v", err, tt.wantError)
			}
			if result != tt.wantResult {
				t.Errorf("GenerateTemplate() got %q, want %q", result, tt.wantResult)
			}
		})
	}
}

// TestGenerateTemplateUndefinedVariable tests error on undefined variable
func TestGenerateTemplateUndefinedVariable(t *testing.T) {
	tests := []struct {
		name        string
		template    string
		context     map[string]string
		wantError   bool
		errorSubstr string
	}{
		{
			name:        "undefined single variable",
			template:    "Hello {{.undefined}}",
			context:     map[string]string{},
			wantError:   true,
			errorSubstr: "undefined",
		},
		{
			name:        "partially defined variables",
			template:    "{{.a}}:{{.b}}",
			context:     map[string]string{"a": "value"},
			wantError:   true,
			errorSubstr: "undefined",
		},
		{
			name:        "missing in context",
			template:    "user={{.username}}",
			context:     map[string]string{"password": "secret"},
			wantError:   true,
			errorSubstr: "undefined",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := GenerateTemplate(tt.template, tt.context)
			if (err != nil) != tt.wantError {
				t.Fatalf("GenerateTemplate() error = %v, wantError = %v", err, tt.wantError)
			}
			if tt.wantError && !strings.Contains(err.Error(), tt.errorSubstr) {
				t.Errorf("GenerateTemplate() error = %v, want error containing %q", err, tt.errorSubstr)
			}
		})
	}
}

// TestGenerateTemplateInvalidSyntax tests error on invalid template syntax
func TestGenerateTemplateInvalidSyntax(t *testing.T) {
	tests := []struct {
		name        string
		template    string
		wantError   bool
		errorSubstr string
	}{
		{
			name:        "unclosed bracket",
			template:    "Hello {{.name",
			wantError:   true,
			errorSubstr: "invalid template syntax",
		},
		{
			name:        "invalid syntax with if",
			template:    "{{if .x}}yes{{else}}no{{end}",
			wantError:   true,
			errorSubstr: "invalid template syntax",
		},
		{
			name:        "empty template variable",
			template:    "Hello {{}}",
			wantError:   true,
			errorSubstr: "invalid template syntax",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := GenerateTemplate(tt.template, map[string]string{})
			if (err != nil) != tt.wantError {
				t.Fatalf("GenerateTemplate() error = %v, wantError = %v", err, tt.wantError)
			}
			if tt.wantError && !strings.Contains(err.Error(), tt.errorSubstr) {
				t.Errorf("GenerateTemplate() error = %v, want error containing %q", err, tt.errorSubstr)
			}
		})
	}
}

// TestDetectTemplateCycleSimple tests simple cycle detection (self-reference)
func TestDetectTemplateCycleSimple(t *testing.T) {
	tests := []struct {
		name        string
		keys        []v1alpha1.KeySpec
		wantError   bool
		errorSubstr string
	}{
		{
			name: "no cycle - independent templates",
			keys: []v1alpha1.KeySpec{
				{
					Name: "username",
					Generator: &v1alpha1.GeneratorConfig{
						Template: &v1alpha1.TemplateGenerator{Template: "admin"},
					},
				},
				{
					Name: "password",
					Generator: &v1alpha1.GeneratorConfig{
						Template: &v1alpha1.TemplateGenerator{Template: "secret"},
					},
				},
			},
			wantError: false,
		},
		{
			name: "no cycle - linear dependency",
			keys: []v1alpha1.KeySpec{
				{
					Name: "username",
					Generator: &v1alpha1.GeneratorConfig{
						Template: &v1alpha1.TemplateGenerator{Template: "admin"},
					},
				},
				{
					Name: "userpass",
					Generator: &v1alpha1.GeneratorConfig{
						Template: &v1alpha1.TemplateGenerator{Template: "{{.username}}:secret"},
					},
				},
			},
			wantError: false,
		},
		{
			name: "self-reference cycle",
			keys: []v1alpha1.KeySpec{
				{
					Name: "username",
					Generator: &v1alpha1.GeneratorConfig{
						Template: &v1alpha1.TemplateGenerator{Template: "Hello {{.username}}"},
					},
				},
			},
			wantError:   true,
			errorSubstr: "cycle detected",
		},
		{
			name: "mutual cycle A -> B -> A",
			keys: []v1alpha1.KeySpec{
				{
					Name: "a",
					Generator: &v1alpha1.GeneratorConfig{
						Template: &v1alpha1.TemplateGenerator{Template: "{{.b}}"},
					},
				},
				{
					Name: "b",
					Generator: &v1alpha1.GeneratorConfig{
						Template: &v1alpha1.TemplateGenerator{Template: "{{.a}}"},
					},
				},
			},
			wantError:   true,
			errorSubstr: "cycle detected",
		},
		{
			name: "spaced self-reference cycle",
			keys: []v1alpha1.KeySpec{
				{
					Name: "username",
					Generator: &v1alpha1.GeneratorConfig{
						Template: &v1alpha1.TemplateGenerator{Template: "Hello {{ .username }}"},
					},
				},
			},
			wantError:   true,
			errorSubstr: "cycle detected",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := DetectTemplateCycle(tt.keys)
			if (err != nil) != tt.wantError {
				t.Fatalf("DetectTemplateCycle() error = %v, wantError = %v", err, tt.wantError)
			}
			if tt.wantError && !strings.Contains(err.Error(), tt.errorSubstr) {
				t.Errorf("DetectTemplateCycle() error = %v, want error containing %q", err, tt.errorSubstr)
			}
		})
	}
}

// TestDetectTemplateCycleComplex tests complex cycle patterns
func TestDetectTemplateCycleComplex(t *testing.T) {
	tests := []struct {
		name        string
		keys        []v1alpha1.KeySpec
		wantError   bool
		errorSubstr string
	}{
		{
			name: "three-node cycle A -> B -> C -> A",
			keys: []v1alpha1.KeySpec{
				{
					Name: "a",
					Generator: &v1alpha1.GeneratorConfig{
						Template: &v1alpha1.TemplateGenerator{Template: "{{.b}}"},
					},
				},
				{
					Name: "b",
					Generator: &v1alpha1.GeneratorConfig{
						Template: &v1alpha1.TemplateGenerator{Template: "{{.c}}"},
					},
				},
				{
					Name: "c",
					Generator: &v1alpha1.GeneratorConfig{
						Template: &v1alpha1.TemplateGenerator{Template: "{{.a}}"},
					},
				},
			},
			wantError:   true,
			errorSubstr: "cycle detected",
		},
		{
			name: "cycle with non-template keys",
			keys: []v1alpha1.KeySpec{
				{
					Name: "random_val",
					Generator: &v1alpha1.GeneratorConfig{
						Random: &v1alpha1.RandomGenerator{Length: 16},
					},
				},
				{
					Name: "a",
					Generator: &v1alpha1.GeneratorConfig{
						Template: &v1alpha1.TemplateGenerator{Template: "{{.b}}"},
					},
				},
				{
					Name: "b",
					Generator: &v1alpha1.GeneratorConfig{
						Template: &v1alpha1.TemplateGenerator{Template: "{{.a}}"},
					},
				},
			},
			wantError:   true,
			errorSubstr: "cycle detected",
		},
		{
			name: "valid complex dependency without cycle",
			keys: []v1alpha1.KeySpec{
				{
					Name: "base",
					Generator: &v1alpha1.GeneratorConfig{
						Template: &v1alpha1.TemplateGenerator{Template: "root"},
					},
				},
				{
					Name: "level1",
					Generator: &v1alpha1.GeneratorConfig{
						Template: &v1alpha1.TemplateGenerator{Template: "{{.base}}_l1"},
					},
				},
				{
					Name: "level2",
					Generator: &v1alpha1.GeneratorConfig{
						Template: &v1alpha1.TemplateGenerator{Template: "{{.level1}}_l2"},
					},
				},
				{
					Name: "level3",
					Generator: &v1alpha1.GeneratorConfig{
						Template: &v1alpha1.TemplateGenerator{Template: "{{.level2}}_l3"},
					},
				},
			},
			wantError: false,
		},
		{
			name: "diamond dependency (no cycle)",
			keys: []v1alpha1.KeySpec{
				{
					Name: "base",
					Generator: &v1alpha1.GeneratorConfig{
						Template: &v1alpha1.TemplateGenerator{Template: "root"},
					},
				},
				{
					Name: "left",
					Generator: &v1alpha1.GeneratorConfig{
						Template: &v1alpha1.TemplateGenerator{Template: "{{.base}}_left"},
					},
				},
				{
					Name: "right",
					Generator: &v1alpha1.GeneratorConfig{
						Template: &v1alpha1.TemplateGenerator{Template: "{{.base}}_right"},
					},
				},
				{
					Name: "merged",
					Generator: &v1alpha1.GeneratorConfig{
						Template: &v1alpha1.TemplateGenerator{Template: "{{.left}};{{.right}}"},
					},
				},
			},
			wantError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := DetectTemplateCycle(tt.keys)
			if (err != nil) != tt.wantError {
				t.Fatalf("DetectTemplateCycle() error = %v, wantError = %v", err, tt.wantError)
			}
			if tt.wantError && !strings.Contains(err.Error(), tt.errorSubstr) {
				t.Errorf("DetectTemplateCycle() error = %v, want error containing %q", err, tt.errorSubstr)
			}
		})
	}
}

// TestDetectTemplateCycleAlphabeticalOrder verifies deterministic processing
func TestDetectTemplateCycleAlphabeticalOrder(t *testing.T) {
	// Create keys in non-alphabetical order
	keys := []v1alpha1.KeySpec{
		{
			Name: "z_key",
			Generator: &v1alpha1.GeneratorConfig{
				Template: &v1alpha1.TemplateGenerator{Template: "value"},
			},
		},
		{
			Name: "a_key",
			Generator: &v1alpha1.GeneratorConfig{
				Template: &v1alpha1.TemplateGenerator{Template: "{{.z_key}}"},
			},
		},
		{
			Name: "m_key",
			Generator: &v1alpha1.GeneratorConfig{
				Template: &v1alpha1.TemplateGenerator{Template: "{{.a_key}}"},
			},
		},
	}

	// Should not error - no cycles despite non-alphabetical order
	err := DetectTemplateCycle(keys)
	if err != nil {
		t.Errorf("DetectTemplateCycle() should handle non-alphabetical key order: %v", err)
	}
}

// TestDetectTemplateCycleCyclePath verifies cycle path reporting
func TestDetectTemplateCycleCyclePath(t *testing.T) {
	keys := []v1alpha1.KeySpec{
		{
			Name: "a",
			Generator: &v1alpha1.GeneratorConfig{
				Template: &v1alpha1.TemplateGenerator{Template: "{{.b}}"},
			},
		},
		{
			Name: "b",
			Generator: &v1alpha1.GeneratorConfig{
				Template: &v1alpha1.TemplateGenerator{Template: "{{.c}}"},
			},
		},
		{
			Name: "c",
			Generator: &v1alpha1.GeneratorConfig{
				Template: &v1alpha1.TemplateGenerator{Template: "{{.a}}"},
			},
		},
	}

	err := DetectTemplateCycle(keys)
	if err == nil {
		t.Fatalf("DetectTemplateCycle() should detect cycle")
	}

	errMsg := err.Error()
	if !strings.Contains(errMsg, "cycle detected") {
		t.Errorf("Error message should contain 'cycle detected', got: %v", errMsg)
	}
	if !strings.Contains(errMsg, "->") {
		t.Errorf("Error message should contain '->' in path, got: %v", errMsg)
	}
}

// TestExtractTemplateDependencies tests the dependency extraction logic
func TestExtractTemplateDependencies(t *testing.T) {
	tests := []struct {
		name     string
		template string
		wantDeps []string
	}{
		{
			name:     "no dependencies",
			template: "static text",
			wantDeps: []string{},
		},
		{
			name:     "single dependency",
			template: "{{.user}}",
			wantDeps: []string{"user"},
		},
		{
			name:     "multiple dependencies",
			template: "{{.user}}:{{.pass}}",
			wantDeps: []string{"pass", "user"},
		},
		{
			name:     "repeated dependency",
			template: "{{.token}}-{{.token}}",
			wantDeps: []string{"token"},
		},
		{
			name:     "underscores in names",
			template: "{{.my_var}}_{{.your_var}}",
			wantDeps: []string{"my_var", "your_var"},
		},
		{
			name:     "complex template",
			template: "postgresql://{{.user}}:{{.password}}@{{.host}}:{{.port}}/{{.database}}",
			wantDeps: []string{"database", "host", "password", "port", "user"},
		},
		{
			name:     "spaced reference",
			template: "{{ .user }}",
			wantDeps: []string{"user"},
		},
		{
			name:     "mixed spacing",
			template: "{{.a}} {{ .b }}",
			wantDeps: []string{"a", "b"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deps := extractTemplateDependencies(tt.template)
			if len(deps) != len(tt.wantDeps) {
				t.Errorf("extractTemplateDependencies() got %v, want %v", deps, tt.wantDeps)
				return
			}
			for i, dep := range deps {
				if dep != tt.wantDeps[i] {
					t.Errorf("extractTemplateDependencies() got %v, want %v", deps, tt.wantDeps)
					return
				}
			}
		})
	}
}

// TestGenerateTemplateEmptyTemplate tests edge cases
func TestGenerateTemplateEmptyTemplate(t *testing.T) {
	_, err := GenerateTemplate("", map[string]string{})
	if err == nil {
		t.Fatalf("GenerateTemplate() with empty template should error")
	}
	if !strings.Contains(err.Error(), "empty") {
		t.Errorf("Error should contain 'empty', got: %v", err)
	}
}

func TestTopologicalSort(t *testing.T) {
	tests := []struct {
		name     string
		keys     []v1alpha1.KeySpec
		expected []string // expected order of key names
		wantErr  bool
	}{
		{
			name: "no templates - alphabetical fallback",
			keys: []v1alpha1.KeySpec{
				{Name: "b", Generator: &v1alpha1.GeneratorConfig{Random: &v1alpha1.RandomGenerator{Length: 8, Encoding: "hex"}}},
				{Name: "a", Generator: &v1alpha1.GeneratorConfig{Random: &v1alpha1.RandomGenerator{Length: 8, Encoding: "hex"}}},
			},
			expected: []string{"a", "b"},
		},
		{
			name: "template depends on non-template",
			keys: []v1alpha1.KeySpec{
				{Name: "connection", Generator: &v1alpha1.GeneratorConfig{Template: &v1alpha1.TemplateGenerator{Template: "user={{.username}};pass={{.password}}"}}},
				{Name: "username", Generator: &v1alpha1.GeneratorConfig{Random: &v1alpha1.RandomGenerator{Length: 8, Encoding: "hex"}}},
				{Name: "password", Generator: &v1alpha1.GeneratorConfig{Password: &v1alpha1.PasswordGenerator{Length: 16, IncludeLowercase: ptr.To(true)}}},
			},
			expected: []string{"password", "username", "connection"},
		},
		{
			name: "chain: a -> b -> c",
			keys: []v1alpha1.KeySpec{
				{Name: "c", Generator: &v1alpha1.GeneratorConfig{Template: &v1alpha1.TemplateGenerator{Template: "val={{.b}}"}}},
				{Name: "b", Generator: &v1alpha1.GeneratorConfig{Template: &v1alpha1.TemplateGenerator{Template: "val={{.a}}"}}},
				{Name: "a", Generator: &v1alpha1.GeneratorConfig{Random: &v1alpha1.RandomGenerator{Length: 8, Encoding: "hex"}}},
			},
			expected: []string{"a", "b", "c"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sorted, err := TopologicalSort(tt.keys)
			if tt.wantErr {
				if err == nil {
					t.Error("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("TopologicalSort() error = %v, wantErr = %v", err, tt.wantErr)
			}
			names := make([]string, len(sorted))
			for i, k := range sorted {
				names[i] = k.Name
			}
			if len(names) != len(tt.expected) {
				t.Fatalf("TopologicalSort() got %v, want %v", names, tt.expected)
			}
			for i := range names {
				if names[i] != tt.expected[i] {
					t.Errorf("TopologicalSort() got %v, want %v", names, tt.expected)
					break
				}
			}
		})
	}
}
