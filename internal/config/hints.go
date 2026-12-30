package config

import (
	"maps"
	"regexp"
	"slices"
	"strings"
)

// hints returns advice about definitions that work, but have a better or a
// safer way to be written. Unlike problems, they do not make a file invalid.
func (c *Config) hints() []ValidationError {
	var hints []ValidationError
	add := func(field, message string) {
		hints = append(hints, ValidationError{Field: field, Message: message})
	}
	for _, name := range slices.Sorted(maps.Keys(c.Env)) {
		v := c.Env[name]
		switch {
		case v.Sh != "":
			add("env/"+name, "sh is going away: "+ShReplacement(name, v.Sh))
		case v.SelfReferencing && strings.Contains(v.Value, ListSeparator):
			add("env/"+name, "use prepend to add entries to a list: they are then removed exactly")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(c.Functions)) {
		if word := endsOnShell(c.Functions[name]); word != "" {
			add("functions/"+name, "ends with "+word+", which does nothing to your shell: a function runs in a process of its own. Define it in your shell's rc file")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(c.Aliases)) {
		if word := endsOnShell(c.Aliases[name].Command); word != "" {
			add("aliases/"+name, "ends with "+word+", which does nothing to your shell: an alias runs in a process of its own. Define it in your shell's rc file")
		}
	}
	return hints
}

var (
	workingDir   = regexp.MustCompile(`\bpwd\b|\$\{?PWD\b`)
	otherCommand = regexp.MustCompile(`\b(git|cat|kubectl|docker|curl|op|vault|aws|gcloud)\b`)
	lastCommand  = regexp.MustCompile(`(?:^|&&|\|\||;)\s*(cd|pushd|popd|export|source|\.)(?:\s+[^;&|]*)?;?\s*$`)
)

// ShReplacement says what to write instead of the sh: command of a variable
func ShReplacement(name, command string) string {
	switch {
	case mentions(command, name):
		return "use prepend to add entries to the variable"
	case otherCommand.MatchString(command):
	case workingDir.MatchString(command) && strings.Contains(command, "sha256sum"):
		return "use the template {{ .USER_WORKING_DIR | sha256sum }}, which gives another value than a command hashing a newline too"
	case workingDir.MatchString(command):
		return "use a template, with {{ .USER_WORKING_DIR }} or {{ .DIRVANA_DIR }}"
	case strings.TrimSpace(command) == "whoami":
		return `use the template {{ env "USER" }}`
	}
	return "run the command in the alias or function that needs its result"
}

// endsOnShell returns the command a script ends with when all it does is
// change the shell running it, which is not the user's
func endsOnShell(script string) string {
	lines := strings.Split(strings.TrimSpace(script), "\n")
	if m := lastCommand.FindStringSubmatch(lines[len(lines)-1]); m != nil {
		return m[1]
	}
	return ""
}
