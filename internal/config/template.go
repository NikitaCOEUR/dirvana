package config

import (
	"bytes"
	"os"
	"strings"
	"sync"
	"text/template"

	"github.com/Masterminds/sprig/v3"
)

// sprigFuncMap is initialized once and reused across all template expansions.
// sprig.TxtFuncMap() allocates ~9.5KB per call; caching it avoids repeated work.
var (
	sprigOnce    sync.Once
	sprigFuncMap template.FuncMap
)

func getSprigFuncMap() template.FuncMap {
	sprigOnce.Do(func() {
		sprigFuncMap = sprig.TxtFuncMap()
	})
	return sprigFuncMap
}

// templateVars returns the variables templates can use, aligned with
// Taskfile conventions (TASKFILE_DIR, USER_WORKING_DIR):
//   - {{.DIRVANA_DIR}} - Directory containing the .dirvana.yml file
//   - {{.USER_WORKING_DIR}} - Directory where the command was invoked
func templateVars(configDir string) map[string]string {
	cwd, err := os.Getwd()
	if err != nil {
		cwd = ""
	}
	return map[string]string{
		"DIRVANA_DIR":      configDir,
		"USER_WORKING_DIR": cwd,
	}
}

// expandTemplate expands a template string using Sprig functions and vars.
func expandTemplate(tmplStr string, vars map[string]string) string {
	// Building a template costs ~40µs and ~44KB (Funcs reflects over every
	// Sprig function), and export pays it for each string of each config on
	// every cd, while most strings hold no template at all.
	if !strings.Contains(tmplStr, "{{") {
		return tmplStr
	}

	// missingkey=error: a key dirvana does not define belongs to another tool's
	// template (docker --format "{{.Names}}", kubectl -o go-template=...), so
	// the string must come back untouched instead of rendering "<no value>".
	tmpl, err := template.New("dirvana").Funcs(getSprigFuncMap()).Option("missingkey=error").Parse(tmplStr)
	if err != nil {
		// If template parsing fails, return original string
		// This allows non-template strings to pass through
		return tmplStr
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, vars); err != nil {
		return tmplStr
	}

	return buf.String()
}
