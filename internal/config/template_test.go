package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExpandTemplate_DirvanaDir(t *testing.T) {
	vars := templateVars("/tmp/test/project")

	result := expand(t, "{{.DIRVANA_DIR}}", vars)
	assert.Equal(t, "/tmp/test/project", result)
}

func TestExpandTemplate_UserWorkingDir(t *testing.T) {
	vars := templateVars("/tmp/test/project")

	cwd, err := os.Getwd()
	require.NoError(t, err)

	result := expand(t, "{{.USER_WORKING_DIR}}", vars)
	assert.Equal(t, cwd, result)
}

func TestExpandTemplate_CombinedVariables(t *testing.T) {
	vars := templateVars("/tmp/test/project")

	result := expand(t, "Project: {{.DIRVANA_DIR}}, CWD: {{.USER_WORKING_DIR}}", vars)
	assert.Contains(t, result, "Project: /tmp/test/project")
	assert.Contains(t, result, "CWD: ")
}

func TestExpandTemplate_WithSprigFunctions(t *testing.T) {
	vars := templateVars("/tmp/test/project")

	tests := []struct {
		name     string
		template string
		expected string
	}{
		{
			name:     "base function",
			template: "{{.DIRVANA_DIR | base}}",
			expected: "project",
		},
		{
			name:     "dir function",
			template: "{{.DIRVANA_DIR | dir}}",
			expected: "/tmp/test",
		},
		{
			name:     "upper function",
			template: "{{.DIRVANA_DIR | base | upper}}",
			expected: "PROJECT",
		},
		{
			name:     "sha256sum + trunc",
			template: "{{.DIRVANA_DIR | sha256sum | trunc 8}}",
			expected: "", // Just check it doesn't error
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := expand(t, tt.template, vars)
			if tt.expected != "" {
				assert.Equal(t, tt.expected, result)
			} else {
				// Just verify it executed without error
				assert.NotEmpty(t, result)
			}
		})
	}
}

func TestExpandTemplate_InvalidTemplate(t *testing.T) {
	vars := templateVars("/tmp/test/project")

	// Invalid template syntax should return original string
	result := expand(t, "{{.INVALID", vars)
	assert.Equal(t, "{{.INVALID", result)
}

func TestExpandTemplate_NoTemplate(t *testing.T) {
	vars := templateVars("/tmp/test/project")

	// Plain text should pass through unchanged
	result := expand(t, "plain text without templates", vars)
	assert.Equal(t, "plain text without templates", result)
}

func TestDecode_ExpandsTemplates(t *testing.T) {
	cfg := decodeRaw(t, map[string]any{
		"aliases": map[string]any{
			"build": "cd {{.DIRVANA_DIR}} && make",
			"deploy": map[string]any{
				"command": "{{.DIRVANA_DIR}}/deploy.sh",
				"else":    "echo 'not in {{.DIRVANA_DIR}}'",
				"when": map[string]any{"all": []any{
					map[string]any{"file": "{{.DIRVANA_DIR}}/config.yml"},
					map[string]any{"any": []any{map[string]any{"dir": "{{.DIRVANA_DIR}}/build"}}},
				}},
			},
		},
		"functions": map[string]any{"goto": "cd {{.DIRVANA_DIR}}"},
		"env": map[string]any{
			"ROOT":   "{{.DIRVANA_DIR}}",
			"NESTED": map[string]any{"value": "{{.DIRVANA_DIR}}/config.yml"},
			"BRANCH": map[string]any{"sh": "cd {{.DIRVANA_DIR}} && git branch"},
		},
	})

	assert.Equal(t, map[string]AliasConfig{
		"build": {Command: "cd /tmp/test/project && make"},
		"deploy": {
			Command: "/tmp/test/project/deploy.sh",
			Else:    "echo 'not in /tmp/test/project'",
			When: &When{All: []When{
				{File: "/tmp/test/project/config.yml"},
				{Any: []When{{Dir: "/tmp/test/project/build"}}},
			}},
		},
	}, cfg.Aliases)
	assert.Equal(t, map[string]string{"goto": "cd /tmp/test/project"}, cfg.Functions)
	assert.Equal(t, map[string]EnvVar{
		"ROOT":   {Value: "/tmp/test/project"},
		"NESTED": {Value: "/tmp/test/project/config.yml"},
		"BRANCH": {Sh: "cd /tmp/test/project && git branch"},
	}, cfg.Env)
}

func TestLoad_WithTemplateExpansion(t *testing.T) {
	// Create a temporary directory and config file
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, ".dirvana.yml")

	configContent := `
env:
  PROJECT_ROOT: "{{.DIRVANA_DIR}}"
  PROJECT_NAME: "{{.DIRVANA_DIR | base}}"

aliases:
  build: "cd {{.DIRVANA_DIR}} && make"

functions:
  goto: "cd {{.DIRVANA_DIR}}"
`

	err := os.WriteFile(configPath, []byte(configContent), 0o644)
	require.NoError(t, err)

	// Load the config
	loader := New()
	cfg, err := loader.Load(configPath)
	require.NoError(t, err)

	// Verify templates were expanded
	assert.Equal(t, tmpDir, cfg.Env["PROJECT_ROOT"].Value)
	assert.Equal(t, filepath.Base(tmpDir), cfg.Env["PROJECT_NAME"].Value)
	assert.Equal(t, "cd "+tmpDir+" && make", cfg.Aliases["build"].Command)
	assert.Equal(t, "cd "+tmpDir, cfg.Functions["goto"])
}

func TestExpandTemplate_WithPathFunctions(t *testing.T) {
	vars := templateVars("/tmp/test/project/subfolder")

	tests := []struct {
		name     string
		template string
		check    func(t *testing.T, result string)
	}{
		{
			name:     "clean function",
			template: "{{.DIRVANA_DIR | clean}}",
			check: func(t *testing.T, result string) {
				assert.Equal(t, "/tmp/test/project/subfolder", filepath.Clean(result))
			},
		},
		{
			name:     "ext function on path with no extension",
			template: "{{.DIRVANA_DIR | ext}}",
			check: func(t *testing.T, result string) {
				assert.Equal(t, "", result)
			},
		},
		{
			name:     "join paths",
			template: "{{.DIRVANA_DIR}}/build",
			check: func(t *testing.T, result string) {
				assert.Equal(t, "/tmp/test/project/subfolder/build", result)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := expand(t, tt.template, vars)
			tt.check(t, result)
		})
	}
}

func TestExpandTemplate_MultipleNesting(t *testing.T) {
	vars := templateVars("/home/user/projects/myapp")

	// Test nested directory structure
	result := expand(t, "{{.DIRVANA_DIR | dir | dir | base}}", vars)
	assert.Equal(t, "user", result)
}

func TestExpandTemplate_ConditionalLogic(t *testing.T) {
	vars := templateVars("/tmp/test/project")

	// Test with Sprig's conditional functions
	result := expand(t, `{{if .DIRVANA_DIR}}has dir{{else}}no dir{{end}}`, vars)
	assert.Equal(t, "has dir", result)
}

func TestExpandTemplate_WithStringFunctions(t *testing.T) {
	vars := templateVars("/tmp/test/project")

	tests := []struct {
		name     string
		template string
		expected string
	}{
		{
			name:     "lower function",
			template: "{{.DIRVANA_DIR | base | lower}}",
			expected: "project",
		},
		{
			name:     "replace function",
			template: `{{.DIRVANA_DIR | base | replace "project" "app"}}`,
			expected: "app",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := expand(t, tt.template, vars)
			assert.Equal(t, tt.expected, result)
		})
	}
}

// Other tools take Go templates too (docker --format, kubectl -o go-template):
// a key dirvana does not define must leave the string to that tool, not
// render it as "<no value>" or empty.
func TestExpandTemplate_ForeignTemplatesPassThrough(t *testing.T) {
	vars := templateVars("/tmp/test/project")

	for _, s := range []string{
		`docker ps --format "{{.Names}}"`,
		`kubectl get pods -o go-template="{{range .items}}{{.metadata.name}}{{end}}"`,
		`echo {{if .MISSING}}yes{{end}}`,
	} {
		assert.Equal(t, s, expand(t, s, vars))
	}

	assert.Equal(t, "cd /tmp/test/project", expand(t, "cd {{.DIRVANA_DIR}}", vars))
}

// expand is expandTemplate for what must not be refused
func expand(t *testing.T, tmplStr string, vars map[string]string) string {
	t.Helper()
	result, err := expandTemplate(tmplStr, vars)
	require.NoError(t, err)
	return result
}

// A cd must not hang, eat the memory or use the network
func TestExpandTemplate_Limits(t *testing.T) {
	for _, tmpl := range []string{
		`{{ getHostByName "localhost" }}`,
		`{{ until 2000000000 }}`,
		`{{ untilStep 0 2000000000 1 }}`,
		`{{ randBytes 1500000000 }}`,
		`{{ seq 2000000000 }}`,
		`{{ repeat 2000000000 "x" }}`,
		`{{ repeat 1000000 "long" }}`,
		`{{ repeat 1000000 "long" | len }}`,
		`{{ repeat 600000 "x" }}{{ repeat 600000 "x" }}`,
		`{{ repeat -1 "x" }}`,
		`{{ indent 2000000000 "x" }}`,
		`{{ randAlpha 2000000000 }}`,
		`{{ range until 9999 }}{{ repeat 1000 "x" }}{{ end }}`,
	} {
		_, err := expandTemplate(tmpl, nil)
		assert.ErrorIs(t, err, errTemplateLimit, tmpl)
	}

	for tmpl, want := range map[string]string{
		`{{ range until 3 }}{{ . }}{{ end }}`: "012",
		`{{ untilStep 0 6 2 }}`:               "[0 2 4]",
		`{{ seq 1 3 }}`:                       "1 2 3",
		`{{ repeat 3 "ab" }}`:                 "ababab",
		`{{ indent 2 "a" }}`:                  "  a",
		`{{ randAlpha 5 | len }}`:             "5",
	} {
		assert.Equal(t, want, expand(t, tmpl, nil), tmpl)
	}
}

// Neither templates nor YAML aliases that multiply can hold a cd
func TestParse_Endless(t *testing.T) {
	bomb := "a0: &a0 [x,x,x,x,x,x,x,x,x,x]\n"
	for i := 1; i < 10; i++ {
		bomb += fmt.Sprintf("a%d: &a%d [%s*a%d]\n", i, i, strings.Repeat(fmt.Sprintf("*a%d, ", i-1), 9), i-1)
	}
	for name, content := range map[string]string{
		"template": `env: {A: "{{ range until 9999 }}{{ range until 9999 }}{{ end }}{{ end }}"}`,
		"aliases":  bomb,
	} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			path := filepath.Join(t.TempDir(), "c.yml")
			require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
			result, err := Validate(path)
			require.ErrorIs(t, err, errTooSlow)
			assert.Nil(t, result)
			assert.Less(t, time.Since(start), 3*parseTimeout)
		})
	}
}
