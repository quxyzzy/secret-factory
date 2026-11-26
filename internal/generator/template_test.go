package generator

import (
	"strings"
	"testing"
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
			errorSubstr: "unknown key",
		},
		{
			name:        "partially defined variables",
			template:    "{{.a}}:{{.b}}",
			context:     map[string]string{"a": "value"},
			wantError:   true,
			errorSubstr: "unknown key",
		},
		{
			name:        "missing in context",
			template:    "user={{.username}}",
			context:     map[string]string{"password": "secret"},
			wantError:   true,
			errorSubstr: "unknown key",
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
// and other constructs disallowed by D1 (only plain {{.key}} substitution).
func TestGenerateTemplateInvalidSyntax(t *testing.T) {
	tests := []struct {
		name        string
		template    string
		values      map[string]string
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
		{
			name:        "if directive rejected",
			template:    "{{if .x}}yes{{end}}",
			wantError:   true,
			errorSubstr: "invalid template syntax",
		},
		{
			name:        "range directive rejected",
			template:    "{{range .x}}{{.y}}{{end}}",
			wantError:   true,
			errorSubstr: "invalid template syntax",
		},
		{
			name:        "printf directive rejected",
			template:    `{{printf "%1000000d" 1}}`,
			wantError:   true,
			errorSubstr: "invalid template syntax",
		},
		{
			name:        "trim markers rejected",
			template:    "{{- .a -}}",
			values:      map[string]string{"a": "x"},
			wantError:   true,
			errorSubstr: "invalid template syntax",
		},
		{
			name:        "no leading dot rejected",
			template:    "{{name}}",
			wantError:   true,
			errorSubstr: "invalid template syntax",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			values := tt.values
			if values == nil {
				values = map[string]string{}
			}
			_, err := GenerateTemplate(tt.template, values)
			if (err != nil) != tt.wantError {
				t.Fatalf("GenerateTemplate() error = %v, wantError = %v", err, tt.wantError)
			}
			if tt.wantError && !strings.Contains(err.Error(), tt.errorSubstr) {
				t.Errorf("GenerateTemplate() error = %v, want error containing %q", err, tt.errorSubstr)
			}
		})
	}
}

// TestGenerateTemplateDottedKey verifies ca.crt-style dotted key names work.
func TestGenerateTemplateDottedKey(t *testing.T) {
	result, err := GenerateTemplate("{{.ca.crt}}", map[string]string{"ca.crt": "CERTDATA"})
	if err != nil {
		t.Fatalf("GenerateTemplate() unexpected error: %v", err)
	}
	if result != "CERTDATA" {
		t.Errorf("GenerateTemplate() got %q, want %q", result, "CERTDATA")
	}
}

// TestGenerateTemplateOutputSizeLimit verifies output >1MiB is rejected.
func TestGenerateTemplateOutputSizeLimit(t *testing.T) {
	chunk := strings.Repeat("x", 600*1024) // 600 KiB
	values := map[string]string{"a": chunk}
	// referenced twice => ~1.17MiB output, over the 1 MiB cap
	_, err := GenerateTemplate("{{.a}}{{.a}}", values)
	if err == nil {
		t.Fatalf("GenerateTemplate() expected error for output over 1MiB, got nil")
	}
	if !strings.Contains(err.Error(), "exceeds maximum size") {
		t.Errorf("GenerateTemplate() error = %v, want error containing %q", err, "exceeds maximum size")
	}
}

// TestGenerateTemplateBaoClientCA verifies the exact live homelab template
// (bao-client-ca) renders identically, including literal newlines.
func TestGenerateTemplateBaoClientCA(t *testing.T) {
	tmpl := "{{.cnpg_ca_crt}}\n{{.pki_int_ca}}\n{{.root_ca}}\n"
	values := map[string]string{
		"cnpg_ca_crt": "CNPG-CA-CERT",
		"pki_int_ca":  "PKI-INT-CA-CERT",
		"root_ca":     "ROOT-CA-CERT",
	}
	want := "CNPG-CA-CERT\nPKI-INT-CA-CERT\nROOT-CA-CERT\n"
	got, err := GenerateTemplate(tmpl, values)
	if err != nil {
		t.Fatalf("GenerateTemplate() unexpected error: %v", err)
	}
	if got != want {
		t.Errorf("GenerateTemplate() got %q, want %q", got, want)
	}
}

// TestTemplateDependencies tests the dependency extraction logic. Order is
// first-appearance (D1), not alphabetical.
func TestTemplateDependencies(t *testing.T) {
	tests := []struct {
		name      string
		template  string
		wantDeps  []string
		wantError bool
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
			name:     "multiple dependencies, first-appearance order",
			template: "{{.user}}:{{.pass}}",
			wantDeps: []string{"user", "pass"},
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
			wantDeps: []string{"user", "password", "host", "port", "database"},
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
		{
			name:     "dotted key",
			template: "{{.ca.crt}}",
			wantDeps: []string{"ca.crt"},
		},
		{
			name:      "invalid syntax errors",
			template:  "{{if .x}}",
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deps, err := TemplateDependencies(tt.template)
			if (err != nil) != tt.wantError {
				t.Fatalf("TemplateDependencies() error = %v, wantError = %v", err, tt.wantError)
			}
			if tt.wantError {
				return
			}
			if len(deps) != len(tt.wantDeps) {
				t.Errorf("TemplateDependencies() got %v, want %v", deps, tt.wantDeps)
				return
			}
			for i, dep := range deps {
				if dep != tt.wantDeps[i] {
					t.Errorf("TemplateDependencies() got %v, want %v", deps, tt.wantDeps)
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
