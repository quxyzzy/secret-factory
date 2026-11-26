package generator

import (
	"fmt"
	"regexp"
	"strings"
)

// maxTemplateOutputBytes caps rendered template output to prevent OOM via
// repeated references to large values (arch A-M6 / sec S-H1).
const maxTemplateOutputBytes = 1 << 20 // 1 MiB

// templateKeyPattern matches {{.key}} / {{ .key }} placeholders. The leading
// dot is required; key chars are letters, digits, '.', '_', '-'.
const templateKeyPattern = `\{\{\s*\.([A-Za-z0-9._-]+)\s*\}\}`

var (
	// placeholderAnchoredRe matches a placeholder anchored at the start of
	// the remaining string, used to validate/consume a "{{" occurrence.
	placeholderAnchoredRe = regexp.MustCompile(`^` + templateKeyPattern)
)

// GenerateTemplate performs plain placeholder substitution on templateStr.
// Only literal {{.key}} / {{ .key }} placeholders are supported (see D1) —
// no conditionals, loops, or functions. Any other "{{" sequence is a parse
// error. Referencing a key absent from values is an error. Output is capped
// at maxTemplateOutputBytes.
func GenerateTemplate(templateStr string, values map[string]string) (string, error) {
	if templateStr == "" {
		return "", fmt.Errorf("template string cannot be empty")
	}

	var b strings.Builder
	i := 0
	for i < len(templateStr) {
		if strings.HasPrefix(templateStr[i:], "{{") {
			m := placeholderAnchoredRe.FindStringSubmatch(templateStr[i:])
			if m == nil {
				return "", fmt.Errorf("invalid template syntax at offset %d", i)
			}
			key := m[1]
			val, ok := values[key]
			if !ok {
				return "", fmt.Errorf("template references unknown key %q", key)
			}
			b.WriteString(val)
			i += len(m[0])
		} else {
			b.WriteByte(templateStr[i])
			i++
		}
		if b.Len() > maxTemplateOutputBytes {
			return "", fmt.Errorf("template output exceeds maximum size of %d bytes", maxTemplateOutputBytes)
		}
	}

	return b.String(), nil
}

// TemplateDependencies extracts the ordered, de-duplicated list of key names
// referenced by {{.key}} placeholders in templateStr, in order of first
// appearance. Returns an error if templateStr contains an invalid "{{"
// sequence (same validation as GenerateTemplate).
func TemplateDependencies(templateStr string) ([]string, error) {
	var deps []string
	seen := make(map[string]bool)

	i := 0
	for i < len(templateStr) {
		if strings.HasPrefix(templateStr[i:], "{{") {
			m := placeholderAnchoredRe.FindStringSubmatch(templateStr[i:])
			if m == nil {
				return nil, fmt.Errorf("invalid template syntax at offset %d", i)
			}
			key := m[1]
			if !seen[key] {
				seen[key] = true
				deps = append(deps, key)
			}
			i += len(m[0])
		} else {
			i++
		}
	}

	return deps, nil
}
