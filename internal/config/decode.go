package config

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// This file holds every rule about what a configuration may contain. A file
// is decoded once, into the final types, and each thing that is wrong is
// noted on the way: Load goes on with what is usable, 'dirvana validate'
// shows the notes. They cannot disagree, since they are the same code. The
// JSON schema only serves editors; a test holds it to the same verdicts.

const (
	// NamePattern is what an alias or a function may be called: one literal
	// word of bash, zsh and fish alike. Names are written bare into the
	// generated code, where another would be read as code: at best a syntax
	// error that loses every other definition, at worst a command run on cd
	// without the approval sh: values need. ~ and ^ are out for zsh, where
	// they are glob operators under extendedglob.
	NamePattern = "^[^-" + unquotable + "][^" + unquotable + "]*$"
	// EnvNamePattern is what every shell accepts as a variable name
	EnvNamePattern = "^[A-Za-z_][A-Za-z0-9_]*$"

	// ReservedPattern is what dirvana calls its own variables and functions.
	// DIRVANA_ENABLED set by a config would turn dirvana off in the session,
	// project loaded for good, and DIRVANA_STATE is what undoes the project.
	ReservedPattern = "^(DIRVANA_|__dirvana)"

	unquotable = "\\s\\x00-\\x1f\\x7f\"'`$\\\\;&|<>(){}\\[\\]*?!#=/~^"
)

var (
	validName    = regexp.MustCompile(NamePattern)
	validEnvName = regexp.MustCompile(EnvNamePattern)
	reservedName = regexp.MustCompile(ReservedPattern)
)

// decoder turns the parsed form of a config file into a Config
type decoder struct {
	vars map[string]string // template variables
	// jsonNumbers says 8080.0 and 8080 are the same number, as in JSON
	jsonNumbers bool
	problems    []ValidationError
	// broken is the first problem that makes the file unusable as a whole
	broken error
}

// decode builds the configuration a file holds. What cannot be used is left
// out and reported; an error means that nothing can be used.
func (d *decoder) decode(raw map[string]any) (*Config, error) {
	cfg := newConfig()

	aliases := d.section(raw, "aliases")
	for _, name := range slices.Sorted(maps.Keys(aliases)) {
		at := "aliases/" + name
		if alias, ok := d.alias(at, aliases[name]); ok && d.name(at, name, validName) {
			cfg.Aliases[name] = alias
		}
	}

	functions := d.section(raw, "functions")
	for _, name := range slices.Sorted(maps.Keys(functions)) {
		at := "functions/" + name
		if body, ok := d.function(at, functions[name]); ok && d.name(at, name, validName) {
			cfg.Functions[name] = body
		}
		if _, exists := aliases[name]; exists {
			d.problem("aliases/"+name, "Name conflict: '%s' is defined as both an alias and a function", name)
		}
	}

	env := d.section(raw, "env")
	for _, name := range slices.Sorted(maps.Keys(env)) {
		at := "env/" + name
		if v, ok := d.envVar(at, name, env[name]); ok && d.name(at, name, validEnvName) {
			cfg.Env[name] = v
		}
	}

	cfg.LocalOnly = d.flag(raw, "local_only")
	cfg.IgnoreGlobal = d.flag(raw, "ignore_global")
	cfg.Templated = holdsTemplate(raw)
	return cfg, d.broken
}

// holdsTemplate reports whether a string anywhere in value may be a template
func holdsTemplate(value any) bool {
	switch v := value.(type) {
	case string:
		return strings.Contains(v, "{{")
	case []any:
		return slices.ContainsFunc(v, holdsTemplate)
	case map[string]any:
		for _, item := range v {
			if holdsTemplate(item) {
				return true
			}
		}
	}
	return false
}

func (d *decoder) problem(field, format string, args ...any) {
	d.problems = append(d.problems, ValidationError{Field: field, Message: fmt.Sprintf(format, args...)})
}

// breaks notes a problem that makes the whole file unusable
func (d *decoder) breaks(field, format string, args ...any) {
	d.problem(field, format, args...)
	if d.broken == nil {
		d.broken = fmt.Errorf("%s: %s", field, fmt.Sprintf(format, args...))
	}
}

// spelling returns a top-level key as the file writes it: any case will do
func spelling(raw map[string]any, key string) string {
	if _, ok := raw[key]; ok {
		return key
	}
	for _, name := range slices.Sorted(maps.Keys(raw)) {
		if strings.EqualFold(name, key) {
			return name
		}
	}
	return key
}

// section returns a top-level mapping. One left empty ("aliases:") has
// nothing in it.
func (d *decoder) section(raw map[string]any, key string) map[string]any {
	switch v := raw[spelling(raw, key)].(type) {
	case nil:
	case map[string]any:
		return v
	default:
		d.breaks(key, "Must be a mapping, not %s", kindOf(v))
	}
	return nil
}

// flag returns a top-level boolean. A quoted one is reported but honoured:
// ignoring local_only: "true" would merge configs the project opted out of.
func (d *decoder) flag(raw map[string]any, key string) bool {
	v := raw[spelling(raw, key)]
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	}
	b, err := strconv.ParseBool(fmt.Sprint(v))
	if err != nil {
		d.breaks(key, "Must be true or false, not %s", kindOf(v))
		return false
	}
	d.problem(key, "Must be true or false, not %s", kindOf(v))
	return b
}

// name checks what a definition is called
func (d *decoder) name(at, name string, valid *regexp.Regexp) bool {
	if reservedName.MatchString(name) {
		d.problem(at, "%q is reserved: names starting with DIRVANA_ or __dirvana are dirvana's own", name)
		return false
	}
	if valid.MatchString(name) {
		return true
	}
	if valid == validEnvName {
		d.problem(at, "%q is not a variable name: use letters, digits and _, not starting with a digit", name)
	} else {
		d.problem(at, "%q cannot be a command name: it is empty, starts with -, or holds a space or a character shells give a meaning to", name)
	}
	return false
}

// text returns a value that has to be a string, templates expanded. An
// absent value is empty and not a problem.
func (d *decoder) text(at string, m map[string]any, key string) string {
	v, present := m[key]
	if !present {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		d.problem(at+"/"+key, "Must be a string, not %s", kindOf(v))
		return ""
	}
	return d.expand(at+"/"+key, s)
}

// expand expands the templates of a string. One that asks for too much makes
// the file unusable: those after it are not even tried.
func (d *decoder) expand(at, s string) string {
	if d.broken != nil {
		return s
	}
	expanded, err := expandTemplate(s, d.vars)
	if err != nil {
		d.breaks(at, "%s", err)
	}
	return expanded
}

// alias decodes one alias. An alias without a usable command is kept: running
// it says so, where dropping it would run whatever else has that name.
func (d *decoder) alias(at string, value any) (AliasConfig, bool) {
	var alias AliasConfig
	before := len(d.problems)

	switch v := value.(type) {
	case string:
		alias.Command = d.expand(at, v)
	case map[string]any:
		alias.Command = d.text(at, v, "command")
		alias.Else = d.text(at, v, "else")
		if completion, ok := v["completion"]; ok {
			d.completion(at+"/completion", completion, &alias)
		}
		if when := v["when"]; when != nil {
			alias.When = d.when(at+"/when", when)
		}
	default:
		d.problem(at, "Must be a command, or a mapping with a command, not %s", kindOf(v))
		return alias, false
	}

	if strings.TrimSpace(alias.Command) == "" && !d.reported(before, at+"/command") {
		d.problem(at, "Alias command is empty")
	}
	return alias, true
}

// reported says whether field has a problem among those noted since n
func (d *decoder) reported(n int, field string) bool {
	return slices.ContainsFunc(d.problems[n:], func(p ValidationError) bool { return p.Field == field })
}

func (d *decoder) completion(at string, value any, alias *AliasConfig) {
	switch v := value.(type) {
	case bool:
		alias.NoCompletion = !v
	case string:
		alias.Completion = v
		if v == "" {
			d.problem(at, "Must name a command, or be false to disable completion")
		}
	default:
		d.problem(at, "Must be a command name or false, not %s", kindOf(v))
	}
}

// when decodes a condition block. Whatever is wrong with it is reported and
// kept in it, so that the alias refuses to run.
func (d *decoder) when(at string, value any) *When {
	w := &When{}
	before := len(d.problems)

	m, ok := value.(map[string]any)
	if !ok {
		d.problem(at, "Must be a mapping of conditions, not %s", kindOf(value))
	}
	for _, key := range slices.Sorted(maps.Keys(m)) {
		at := at + "/" + key
		switch key {
		case "file":
			w.File = d.condition(at, m[key], true)
		case "dir":
			w.Dir = d.condition(at, m[key], true)
		case "var":
			w.Var = d.condition(at, m[key], false)
		case "command":
			w.Command = d.condition(at, m[key], false)
		case "all":
			w.All = d.whens(at, m[key])
		case "any":
			w.Any = d.whens(at, m[key])
		default:
			d.problem(at, "Unknown condition: use file, var, dir, command, all or any")
		}
	}

	if len(d.problems) == before {
		if err := w.Check(); err != nil {
			d.problem(at, "%v", err)
		}
	}
	if len(d.problems) > before {
		first := d.problems[before]
		w.Unreadable = first.Field + ": " + first.Message
	}
	return w
}

// condition decodes what a condition tests, which some take as a template
func (d *decoder) condition(at string, value any, template bool) string {
	s, ok := value.(string)
	switch {
	case !ok:
		d.problem(at, "Must be a string, not %s", kindOf(value))
		return ""
	case s == "":
		// Left out, it would leave a weaker guard than the one written
		d.problem(at, "Is empty")
		return ""
	case !template:
		return s
	}
	return d.expand(at, s)
}

func (d *decoder) whens(at string, value any) []When {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		d.problem(at, "Must be a list of conditions, with at least one")
		return nil
	}
	whens := make([]When, len(items))
	for i, item := range items {
		whens[i] = *d.when(at+"/"+strconv.Itoa(i), item)
	}
	return whens
}

// function decodes a function body. One without any command is dropped: a
// body of blanks and comments is a syntax error in bash and zsh, which would
// take every other definition down with it.
func (d *decoder) function(at string, value any) (string, bool) {
	body, ok := value.(string)
	if !ok {
		d.problem(at, "Must be a string, not %s", kindOf(value))
		return "", false
	}
	body = d.expand(at, body)
	for _, line := range strings.Split(body, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			return body, true
		}
	}
	d.problem(at, "Function body is empty")
	return "", false
}

// envVar decodes one environment variable
func (d *decoder) envVar(at, name string, value any) (EnvVar, bool) {
	var v EnvVar

	m, isMap := value.(map[string]any)
	if !isMap {
		s, ok := d.scalar(at, value)
		v.Value = d.envText(at, name, s, &v)
		return v, ok
	}

	if prepend, present := m["prepend"]; present {
		if len(m) > 1 {
			d.problem(at, "prepend adds to the variable, and cannot go with value or sh")
			return v, false
		}
		v.Prepend = d.entries(at+"/prepend", prepend)
		return v, len(v.Prepend) > 0
	}
	if sh, present := m["sh"]; present {
		s, ok := sh.(string)
		switch {
		case !ok:
			d.problem(at+"/sh", "Must be a string, not %s", kindOf(sh))
		case strings.TrimSpace(s) == "":
			d.problem(at+"/sh", "Shell command is empty")
		default:
			v.Sh = d.envText(at+"/sh", name, s, &v)
			v.SelfReferencing = v.SelfReferencing || mentions(v.Sh, name)
			return v, true
		}
	}
	if static, present := m["value"]; present {
		s, ok := d.scalar(at, static)
		v.Value = d.envText(at, name, s, &v)
		return v, ok
	}
	if _, present := m["sh"]; !present {
		d.problem(at, "Must have a value, entries to prepend or a sh command")
	}
	return v, false
}

// entries decodes what to put in front of a list such as PATH. A relative
// entry starts from the directory of the config: in PATH, it would otherwise
// be looked for in whatever directory the user is.
func (d *decoder) entries(at string, value any) []string {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		d.problem(at, "Must be a list of entries, with at least one")
		return nil
	}
	entries := make([]string, len(items))
	for i, item := range items {
		at := at + "/" + strconv.Itoa(i)
		s, ok := item.(string)
		if !ok {
			d.problem(at, "Must be a string, not %s", kindOf(item))
			return nil
		}
		entry := d.expand(at, s)
		switch {
		case strings.TrimSpace(entry) == "":
			d.problem(at, "Is empty, which would mean the current directory")
			return nil
		case strings.Contains(entry, ListSeparator):
			d.problem(at, "Holds %q, which separates entries: write them apart", ListSeparator)
			return nil
		case strings.HasPrefix(entry, "~"):
			d.problem(at, `~ is not expanded: use {{ env "HOME" }}`)
			return nil
		case !filepath.IsAbs(entry):
			entry = filepath.Join(d.vars["DIRVANA_DIR"], entry)
		}
		entries[i] = entry
	}
	return unique(entries)
}

// envText expands the definition of a variable, noting in v whether its
// template reads the variable itself, which no longer shows once expanded
func (d *decoder) envText(at, name, text string, v *EnvVar) string {
	v.SelfReferencing = strings.Contains(text, "{{") && mentions(text, name)
	return d.expand(at, text)
}

// mentions reports whether text holds name as a whole word
func mentions(text, name string) bool {
	return strings.Contains(text, name) &&
		regexp.MustCompile(`\b`+regexp.QuoteMeta(name)+`\b`).MatchString(text)
}

// scalar renders an env value as the string the shell gets. It refuses a
// decimal number: the parser already turned 1.20 into 1.2, so the spelling
// the user meant is gone (in YAML it is read back from the file, see
// keepEnvLiterals). JSON has one number type, so an integral JSON number is
// an integer, however it is written.
func (d *decoder) scalar(at string, value any) (string, bool) {
	switch x := value.(type) {
	case string:
		return x, true
	case bool, int, int64, uint64, json.Number:
		return fmt.Sprint(x), true
	case float64:
		if d.jsonNumbers && x == math.Trunc(x) && !math.IsInf(x, 0) {
			return strconv.FormatFloat(x, 'f', -1, 64), true
		}
		d.problem(at, "Value %v must be quoted to keep it as written (an unquoted 1.20 reads as 1.2)", x)
	default:
		d.problem(at, "Must be a string, a number or a boolean, not %s", kindOf(x))
	}
	return "", false
}

// kindOf names a value the way someone editing the file would
func kindOf(v any) string {
	switch v.(type) {
	case nil:
		return "empty"
	case string:
		return "a string"
	case bool:
		return "a boolean"
	case int, int64, uint64, float64, json.Number:
		return "a number"
	case []any:
		return "a list"
	case map[string]any:
		return "a mapping"
	}
	return "a date"
}
