package completion

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/NikitaCOEUR/dirvana/internal/shell"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// installJust puts a just printing its completion, and counting how many
// times it is asked for it, in a directory
func installJust(t *testing.T, script string) (dir, asked string) {
	t.Helper()
	dir = t.TempDir()
	asked = filepath.Join(t.TempDir(), "asked")
	body := "#!/bin/sh\necho \"$PWD $*\" >>'" + asked + "'\n" + script + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "just"), []byte(body), 0o755))
	return dir, asked
}

func TestOwnScript(t *testing.T) {
	if NewScriptCompleter("").findCompletionScript("just") != "" {
		t.Skip("just has an installed script")
	}
	path := os.Getenv("PATH")
	t.Run("asked once, away from the project", func(t *testing.T) {
		dir, asked := installJust(t, `echo 'complete -W "build test" just; _f() { COMPREPLY=(build); }; complete -F _f just'`)
		t.Setenv("PATH", dir+":"+path)
		wd := enterTempDir(t)
		s := NewScriptCompleter(t.TempDir())
		for range 2 {
			got, err := s.Complete(t.Context(), "just", []string{"b"})
			require.NoError(t, err)
			assert.Equal(t, []Suggestion{{Value: "build"}}, got)
		}
		said, err := os.ReadFile(asked)
		require.NoError(t, err)
		assert.Regexp(t, `^\S+ --completions bash\n$`, string(said))
		assert.NotContains(t, string(said), wd)
	})
	t.Run("a version without it is asked once", func(t *testing.T) {
		dir, asked := installJust(t, "exit 2")
		t.Setenv("PATH", dir+":"+path)
		cacheDir := t.TempDir()
		for range 2 {
			assert.Empty(t, ownScript(t.Context(), cacheDir, "just"))
		}
		said, err := os.ReadFile(asked)
		require.NoError(t, err)
		assert.Regexp(t, `^[^\n]*\n$`, string(said))
	})
	t.Run("never that of a project", func(t *testing.T) {
		dir, asked := installJust(t, "echo complete")
		t.Setenv("PATH", dir+":"+path)
		// Entered with dirvana, which put the directory in front of the PATH
		state := shell.State{Env: map[string]*string{"PATH": &path}}
		t.Setenv(shell.StateVar, state.Value())
		assert.Empty(t, ownScript(t.Context(), t.TempDir(), "just"))
		assert.NoFileExists(t, asked)
	})
}

// The variables of a project that can run code do not reach the script
func TestScriptCompleter_RunsWithTheUsersVariables(t *testing.T) {
	cacheDir := t.TempDir()
	installScript(t, cacheDir, "dirvana-fake-tool", `
_fake() { COMPREPLY=("options=${NODE_OPTIONS-none}" "pager=$PAGER" "plain=$PLAIN"); }
complete -F _fake dirvana-fake-tool
`)
	less := "less"
	state := shell.State{Env: map[string]*string{"NODE_OPTIONS": nil, "PAGER": &less, "PLAIN": nil}}
	t.Setenv(shell.StateVar, state.Value())
	t.Setenv("NODE_OPTIONS", "--require ./x.js")
	t.Setenv("PAGER", "./x")
	t.Setenv("PLAIN", "project")
	got, err := NewScriptCompleter(cacheDir).Complete(t.Context(), "dirvana-fake-tool", []string{""})
	require.NoError(t, err)
	assert.ElementsMatch(t, []Suggestion{{Value: "options=none"}, {Value: "pager=less"}, {Value: "plain=project"}}, got)
}

func TestSplitWords(t *testing.T) {
	assert.Equal(t, []string{"--a", "=", "b", "c", ":", "d", "", "x", "==", "y"}, splitWords([]string{"--a=b", "c:d", "", "x==y"}))
}

func TestReadScriptOutput(t *testing.T) {
	enterTempDir(t)
	require.NoError(t, os.Mkdir("src", 0o755))

	got := readScriptOutput([]byte("src\nmain.go\nsrc\n\x1f filenames "))
	assert.Equal(t, []Suggestion{{Value: "src/"}, {Value: "main.go"}}, got.suggestions)
	assert.False(t, got.noFiles)

	got = readScriptOutput([]byte("--out=\n--all \n\x1f nospace "))
	assert.Equal(t, []Suggestion{{Value: "--out=", NoSpace: true}, {Value: "--all"}}, got.suggestions)
	assert.True(t, got.noFiles)

	assert.False(t, readScriptOutput([]byte("\x1f default ")).noFiles)
}

func TestWholeWords(t *testing.T) {
	for _, tt := range []struct{ word, value, want string }{
		{"test:u", "unit", "test:unit"},
		{"test:u", "test:unit", "test:unit"},
		{"--out=j", "json", "--out=json"},
		{"--out", "--output", "--output"},
		{"", "a", "a"},
	} {
		s := []Suggestion{{Value: tt.value}}
		wholeWords(s, tt.word)
		assert.Equal(t, tt.want, s[0].Value, tt.word)
	}
}

// The first completer in the order wins over a faster one
func TestEngine_Complete_PrefersTheFirstCompleter(t *testing.T) {
	engine := NewEngine(t.TempDir())
	engine.completers = []namedCompleter{
		{"First", &mockCompleter{supportsResult: true, suggestions: []Suggestion{{Value: "a"}}, delay: 60_000_000}},
		{"Faster", &mockCompleter{supportsResult: true, suggestions: []Suggestion{{Value: "b"}}}},
	}
	result, err := engine.Complete("tool", []string{""})
	require.NoError(t, err)
	assert.Equal(t, "First", result.Source)
}
