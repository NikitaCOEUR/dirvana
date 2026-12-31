package shell

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"unicode/utf8"
)

// StateVar names the environment variable in which a shell session keeps
// what dirvana defined in it. The hook runs 'dirvana export' as a child of
// that shell, so the next export reads it back from its own environment:
// each session undoes what it was actually given, whatever the config files
// say by now and whatever other sessions did, with no change to the hooks
// already installed.
const StateVar = "DIRVANA_STATE"

// givenPrefix starts the name of the variable recording the value dirvana
// gave to one defined from its own value. Only the shell knows that value
// when it comes from a command, hence a variable rather than the state.
const givenPrefix = "DIRVANA_GIVEN_"

// MaxValue is the length above which a variable must not be exported: Linux
// refuses to start any program with one of 128 KiB, name included, and the
// shell can then do nothing, not even leave the project.
const MaxValue = 120_000

// MaxTotal is how much the variables of a project can hold together. Systems
// limit the whole environment too, macOS to 1 MB with the arguments.
const MaxTotal = 500_000

// A state of more than compressFrom bytes is compressed, after a mark that
// base64 cannot start with
const (
	compressFrom   = 4096
	compressedMark = "~"
)

// State is what dirvana defined in a shell session. Env maps each variable
// to the value it had before dirvana first set it, nil when it had none.
type State struct {
	Aliases   []string           `json:"aliases,omitempty"`
	Functions []string           `json:"functions,omitempty"`
	Env       map[string]*string `json:"env,omitempty"`
	// Lists has the entries put in front of variables such as PATH
	Lists map[string][]string `json:"lists,omitempty"`
	// Bytes says each character of the strings stands for a byte. Only the
	// recorded form has it, for a variable that is not UTF-8.
	Bytes bool `json:"bytes,omitempty"`
	// recorded says the session carried a state at all. Every export
	// leaves one, empty or not, so only a session whose hook ran an older
	// dirvana - or that lost its environment - has none.
	recorded bool
}

// Recorded reports whether the session carried a state, as opposed to one
// that never had dirvana record what it gave
func (s State) Recorded() bool {
	return s.recorded
}

// ParseState reads back a StateVar value. An empty value is an empty state:
// the session has nothing from dirvana, or was opened before dirvana kept
// one, in which case there is nothing known to undo.
func ParseState(value string) (State, error) {
	var state State
	if value == "" {
		return state, nil
	}
	encoded, compressed := strings.CutPrefix(value, compressedMark)
	data, err := base64.RawURLEncoding.DecodeString(encoded)
	if err == nil && compressed {
		data, err = io.ReadAll(io.LimitReader(flate.NewReader(bytes.NewReader(data)), 1<<26))
	}
	if err != nil {
		return State{}, fmt.Errorf("invalid %s: %w", StateVar, err)
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return State{}, fmt.Errorf("invalid %s: %w", StateVar, err)
	}
	if state.Bytes {
		state.Bytes = false
		state = state.mapStrings(runesToBytes)
	}
	state.recorded = true
	return state, nil
}

// NextState is the state of a session that had prev and is given these
// definitions. A variable dirvana already set keeps the value it had before
// dirvana: the one the process sees now is dirvana's own.
func NextState(prev State, aliases, functions, envVars []string) State {
	next := State{
		Aliases:   sortedNames(aliases),
		Functions: sortedNames(functions),
	}
	if len(envVars) > 0 {
		next.Env = make(map[string]*string, len(envVars))
	}
	for _, name := range envVars {
		if origin, ok := prev.Env[name]; ok {
			next.Env[name] = origin
		} else {
			next.Env[name] = lookupEnv(name)
		}
	}
	return next
}

// WithUnknownOrigins adds variables whose value before dirvana is unknown:
// leaving unsets them, and setting them again records no original value
func (s State) WithUnknownOrigins(envVars []string) State {
	if len(envVars) == 0 {
		return s
	}
	env := make(map[string]*string, len(s.Env)+len(envVars))
	for name, origin := range s.Env {
		env[name] = origin
	}
	for _, name := range envVars {
		env[name] = nil
	}
	s.Env = env
	return s
}

// Empty reports whether the session holds nothing from dirvana
func (s State) Empty() bool {
	return len(s.Aliases) == 0 && len(s.Functions) == 0 && len(s.Env) == 0 && len(s.Lists) == 0
}

// ResetEnv gives back, in this process, the value they had before dirvana to
// the variables of the session: all of them, or only those given. A config
// is evaluated from there. PATH: {sh: echo "/x:$PATH"}, applied to its own
// result, would grow each time, and a template must not read what the project
// one comes from had set.
//
// In a variable defined from its own value, what the user changed since is
// kept, and is from then on the value to go back to: with an activated
// virtualenv, /venv:/x:/usr/bin becomes /venv:/usr/bin. Returned are the
// state saying so, the names of the variables, and what puts them back as
// they were in this process.
func (s State) ResetEnv(only ...string) (next State, reset []string, undo func()) {
	next = s
	next.Env = maps.Clone(s.Env)
	before := make(map[string]*string)
	for _, name := range sortedKeys(s.Env) {
		if len(only) > 0 && !slices.Contains(only, name) {
			continue
		}
		reset = append(reset, name)
		before[name] = lookupEnv(name)
		given, ok := os.LookupEnv(givenPrefix + name)
		if current := before[name]; ok && (current == nil || *current != given) {
			next.Env[name] = withoutGiven(current, given, s.Env[name])
		}
		setEnv(name, next.Env[name])
	}
	return next, reset, func() {
		for name, value := range before {
			setEnv(name, value)
		}
	}
}

// withoutGiven returns the value the user left a variable at, without what
// dirvana added to origin to make given.
func withoutGiven(current *string, given string, origin *string) *string {
	if current == nil || given == "" {
		return current
	}
	was := ""
	if origin != nil {
		was = *origin
	}
	// What was added ends or starts with what separates the entries. It
	// cannot be told apart without an original value next to it: these are
	// the separators in use then.
	before, after, separators := "", "", ": "
	if was != "" {
		var ok bool
		if before, ok = strings.CutSuffix(given, was); !ok {
			if before, after, ok = strings.Cut(given, was); !ok {
				before, after = "", ""
			}
		}
		if before != "" {
			separators = before[len(before)-1:]
		} else if after != "" {
			separators = after[:1]
		}
	}

	value, found := replaceEntries(*current, given, was, separators)
	if !found && was != "" {
		// The rest changed too: deactivate puts back the PATH its virtualenv
		// was activated with, where what dirvana added is in front of
		// another value
		value, _ = replaceEntries(value, before, "", separators)
		value, _ = replaceEntries(value, after, "", separators)
	}
	return &value
}

// replaceEntries replaces the first occurrence of old in a list that starts
// and ends at the edge of an entry: /a:/b is not in /home/a:/b. Any character
// of separators separates two entries.
func replaceEntries(list, old, replacement, separators string) (string, bool) {
	if old == "" {
		return list, false
	}
	separates := func(c byte) bool { return strings.IndexByte(separators, c) >= 0 }
	for from := 0; ; from++ {
		i := strings.Index(list[from:], old)
		if i < 0 {
			return list, false
		}
		from += i
		end := from + len(old)
		starts := from == 0 || separates(old[0]) || separates(list[from-1])
		ends := end == len(list) || separates(old[len(old)-1]) || separates(list[end])
		if starts && ends {
			return list[:from] + replacement + list[end:], true
		}
	}
}

// lookupEnv returns a variable of this process, nil when it is not set
func lookupEnv(name string) *string {
	if value, ok := os.LookupEnv(name); ok {
		return &value
	}
	return nil
}

// setEnv sets a variable of this process, or unsets it for nil
func setEnv(name string, value *string) {
	if value != nil {
		_ = os.Setenv(name, *value)
	} else {
		_ = os.Unsetenv(name)
	}
}

// GenerateEnvReset generates the code doing in the session what ResetEnv,
// which returned these, did here, and dropping the recorded values. It goes
// before the code defining the variables again.
func GenerateEnvReset(next State, reset []string, shell string) string {
	var out strings.Builder
	for _, name := range reset {
		if origin := next.Env[name]; origin != nil {
			out.WriteString(exportLine(shell, name, *origin) + "\n")
		} else {
			out.WriteString(unsetLine(shell, name) + "\n")
		}
		if _, ok := os.LookupEnv(givenPrefix + name); ok {
			out.WriteString(unsetLine(shell, givenPrefix+name) + "\n")
		}
	}
	return out.String()
}

// Value is the state as StateVar holds it: a single word of plain
// characters, which ParseState reads back
func (s State) Value() string {
	// JSON would replace the bytes that are not UTF-8, and leaving the project
	// would give the user another value than the one they had
	valid := true
	s.mapStrings(func(text string) string {
		valid = valid && utf8.ValidString(text)
		return text
	})
	if !valid {
		s = s.mapStrings(bytesToRunes)
		s.Bytes = true
	}
	// Marshalling strings, slices and maps cannot fail
	data, _ := json.Marshal(s)
	if len(data) > compressFrom {
		var out bytes.Buffer
		// Neither can fail: the level is valid, and a buffer takes everything
		w, _ := flate.NewWriter(&out, flate.BestSpeed)
		_, _ = w.Write(data)
		_ = w.Close()
		return compressedMark + base64.RawURLEncoding.EncodeToString(out.Bytes())
	}
	return base64.RawURLEncoding.EncodeToString(data)
}

// mapStrings returns s with f applied to each string it holds
func (s State) mapStrings(f func(string) string) State {
	each := func(texts []string) []string {
		texts = slices.Clone(texts)
		for i := range texts {
			texts[i] = f(texts[i])
		}
		return texts
	}
	s.Aliases, s.Functions = each(s.Aliases), each(s.Functions)
	env, lists := s.Env, s.Lists
	s.Env, s.Lists = maps.Clone(env), maps.Clone(lists)
	clear(s.Env)
	clear(s.Lists)
	for name, value := range env {
		if value != nil {
			mapped := f(*value)
			value = &mapped
		}
		s.Env[f(name)] = value
	}
	for name, entries := range lists {
		s.Lists[f(name)] = each(entries)
	}
	return s
}

func bytesToRunes(text string) string {
	runes := make([]rune, len(text))
	for i := range len(text) {
		runes[i] = rune(text[i])
	}
	return string(runes)
}

func runesToBytes(text string) string {
	var out strings.Builder
	for _, r := range text {
		out.WriteByte(byte(r & 0xff))
	}
	return out.String()
}

// sortedNames copies names in a stable order, so the same definitions
// always give the same state and the same code
func sortedNames(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	return slices.Sorted(slices.Values(names))
}

// GenerateCleanupCode generates the code moving a session from prev to
// next: it removes what prev defined and next does not, gives the variables
// leaving the session the value they had before dirvana, and records next as
// the session state, even an empty one: a session without any is taken for
// one dirvana never recorded. Returns "" when there is nothing to do. shell can
// be "bash", "zsh" or "fish"; anything else gets bash syntax.
func GenerateCleanupCode(prev, next State, shell string) string {
	var lines []string
	// Names left out were never defined: fish would lose its own cd
	defined := func(names []string) []string {
		return slices.DeleteFunc(names, func(name string) bool { return Refuses(shell, name) })
	}
	lines = append(lines, generateAliasCleanup(defined(missing(prev.Aliases, next.Aliases)), shell)...)
	lines = append(lines, generateFunctionCleanup(defined(missing(prev.Functions, next.Functions)), shell)...)
	lines = append(lines, generateEnvRestore(prev.Env, next.Env, shell)...)
	if len(lines) > 0 {
		lines = append([]string{"# Dirvana cleanup"}, lines...)
	}

	if !next.Empty() || !prev.Empty() || !prev.recorded {
		lines = append(lines, exportLine(shell, StateVar, next.Value()))
	}

	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

// missing returns the names of prev that are not in next
func missing(prev, next []string) []string {
	kept := make(map[string]bool, len(next))
	for _, name := range next {
		kept[name] = true
	}
	var out []string
	for _, name := range prev {
		if !kept[name] {
			out = append(out, name)
		}
	}
	return out
}

// generateAliasCleanup generates the command removing aliases: real ones in
// bash, functions elsewhere (see Generate). A bash function the user has under
// the same name stays. A command of the same name gets the completion it had
// back: dirvana, which has none for it outside of the project, would still be
// asked. In fish, both apply together.
func generateAliasCleanup(aliases []string, shell string) []string {
	if len(aliases) == 0 || shell == Fish {
		return generateFunctionCleanup(aliases, shell)
	}
	restore := fmt.Sprintf("if typeset -f __dirvana_restore_completion >/dev/null; then __dirvana_restore_completion %s; fi", strings.Join(aliases, " "))
	if shell == Zsh {
		return append(generateFunctionCleanup(aliases, shell), restore)
	}
	return []string{unalias(aliases...), restore}
}

// generateFunctionCleanup generates the command removing functions, without
// tripping set -e when one is gone already
func generateFunctionCleanup(functions []string, shell string) []string {
	if len(functions) == 0 {
		return nil
	}
	names := strings.Join(functions, " ")
	if shell == Fish {
		return []string{"functions -e " + names + " 2>/dev/null; or true"}
	}
	return []string{"unset -f " + names + " 2>/dev/null || true"}
}

// generateEnvRestore gives each variable of prev that next no longer sets
// the value it had before dirvana, or unsets it when it had none
func generateEnvRestore(prev, next map[string]*string, shell string) []string {
	var lines []string
	for _, name := range sortedKeys(prev) {
		if _, kept := next[name]; kept {
			continue
		}
		if origin := prev[name]; origin != nil {
			lines = append(lines, exportLine(shell, name, *origin))
		} else {
			lines = append(lines, unsetLine(shell, name))
		}
	}
	return lines
}

// exportLine sets and exports a variable
func exportLine(shell, name, value string) string {
	if shell == Fish {
		return "set -gx " + name + " " + quote(Fish, value)
	}
	return unlessReadOnly(shell, name) + "export " + name + "=" + quote(shell, value)
}

// unsetLine removes a variable
func unsetLine(shell, name string) string {
	if shell == Fish {
		return "set -e " + name
	}
	return unlessReadOnly(shell, name) + "unset " + name
}

// unlessReadOnly returns what makes the rest of the line skip a variable zsh
// or the user made read-only. Zsh stops the whole generated code at an
// attempt to change one: the session would lose the rest of its project, and
// could no longer leave it. Bash and fish only say so and go on.
func unlessReadOnly(shell, name string) string {
	if shell != Zsh || strings.HasPrefix(name, "DIRVANA_") {
		return ""
	}
	return "[[ ${(t)" + name + "-} = *readonly* ]] || "
}
