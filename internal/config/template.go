package config

import (
	"bytes"
	"errors"
	"fmt"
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
		limitFuncs(sprigFuncMap)
	})
	return sprigFuncMap
}

// Templates are expanded on cd, which must neither eat the memory nor reach
// the network, whatever a config says. parseTimeout covers the time they take.
const (
	// maxTemplateSize is the longest result, and maxTemplateCount the longest
	// list, a template can make
	maxTemplateSize  = 1 << 20
	maxTemplateCount = 10_000
)

// errTemplateLimit marks a template that must not be expanded, unlike one
// that cannot be, which is taken for another tool's and left as written
var errTemplateLimit = errors.New("template refused")

// limitFuncs replaces the functions that a template could abuse
func limitFuncs(funcs template.FuncMap) {
	funcs["getHostByName"] = func(string) (string, error) {
		return "", fmt.Errorf("%w: getHostByName would use the network on cd", errTemplateLimit)
	}

	count := func(n int) error {
		if n > maxTemplateCount || n < -maxTemplateCount {
			return fmt.Errorf("%w: it counts to more than %d", errTemplateLimit, maxTemplateCount)
		}
		return nil
	}
	until := funcs["until"].(func(int) []int)
	funcs["until"] = func(n int) ([]int, error) {
		if err := count(n); err != nil {
			return nil, err
		}
		return until(n), nil
	}
	untilStep := funcs["untilStep"].(func(int, int, int) []int)
	funcs["untilStep"] = func(start, stop, step int) ([]int, error) {
		if err := errors.Join(count(start), count(stop)); err != nil {
			return nil, err
		}
		return untilStep(start, stop, step), nil
	}
	seq := funcs["seq"].(func(...int) string)
	funcs["seq"] = func(params ...int) (string, error) {
		for _, n := range params {
			if err := count(n); err != nil {
				return "", err
			}
		}
		return seq(params...), nil
	}
	repeat := funcs["repeat"].(func(int, string) string)
	funcs["repeat"] = func(n int, s string) (string, error) {
		if n < 0 || n > maxTemplateSize || n*len(s) > maxTemplateSize {
			return "", fmt.Errorf("%w: its result is too long", errTemplateLimit)
		}
		return repeat(n, s), nil
	}
	for _, name := range []string{"indent", "nindent"} {
		indent := funcs[name].(func(int, string) string)
		funcs[name] = func(n int, s string) (string, error) {
			if err := count(n); err != nil {
				return "", err
			}
			return indent(n, s), nil
		}
	}
	randBytes := funcs["randBytes"].(func(int) (string, error))
	funcs["randBytes"] = func(n int) (string, error) {
		if err := count(n); err != nil {
			return "", err
		}
		return randBytes(n)
	}
	for _, name := range []string{"randAlphaNum", "randAlpha", "randAscii", "randNumeric"} {
		random := funcs[name].(func(int) string)
		funcs[name] = func(n int) (string, error) {
			if err := count(n); err != nil {
				return "", err
			}
			return random(n), nil
		}
	}
}

// limitedBuffer refuses to grow past maxTemplateSize
type limitedBuffer struct{ bytes.Buffer }

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > maxTemplateSize {
		return 0, fmt.Errorf("%w: its result is too long", errTemplateLimit)
	}
	return b.Buffer.Write(p)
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
// What is not a valid template comes back as written; an error means one that
// asks for too much.
func expandTemplate(tmplStr string, vars map[string]string) (string, error) {
	// Building a template costs ~40µs and ~44KB (Funcs reflects over every
	// Sprig function), and export pays it for each string of each config on
	// every cd, while most strings hold no template at all.
	if !strings.Contains(tmplStr, "{{") {
		return tmplStr, nil
	}

	// missingkey=error: a key dirvana does not define belongs to another tool's
	// template (docker --format "{{.Names}}", kubectl -o go-template=...), so
	// the string must come back untouched instead of rendering "<no value>".
	tmpl, err := template.New("dirvana").Funcs(getSprigFuncMap()).Option("missingkey=error").Parse(tmplStr)
	if err != nil {
		// If template parsing fails, return original string
		// This allows non-template strings to pass through
		return tmplStr, nil
	}

	var buf limitedBuffer
	switch err := tmpl.Execute(&buf, vars); {
	case errors.Is(err, errTemplateLimit):
		return tmplStr, err
	case err != nil:
		return tmplStr, nil
	}
	return buf.String(), nil
}
