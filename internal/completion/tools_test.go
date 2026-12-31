package completion

import (
	"os"
	"path/filepath"
	"testing"
	"time"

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

func TestOwnScript_BesideTheTool(t *testing.T) {
	// The temporary directory is behind a link on macOS
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(root, "sdk/bin"), 0o755))
	require.NoError(t, os.Mkdir(filepath.Join(root, "links"), 0o755))
	program := filepath.Join(root, "sdk/bin/gcloud")
	link := filepath.Join(root, "links/gcloud")
	t.Setenv("PATH", "links:"+filepath.Join(root, "links"))
	assert.Empty(t, ownScript(t.Context(), "", "gcloud"), "not installed")

	require.NoError(t, os.WriteFile(program, []byte("#!/bin/sh\n"), 0o755))
	require.NoError(t, os.Symlink(program, link))
	assert.Empty(t, ownScript(t.Context(), "", "gcloud"), "installed without its script")

	// The directory is that of the program, not of the link to it
	script := filepath.Join(root, "sdk/completion.bash.inc")
	require.NoError(t, os.WriteFile(script, []byte("complete -W a gcloud\n"), 0o600))
	assert.Equal(t, script, ownScript(t.Context(), "", "gcloud"))
}

func TestOwnScript_Known(t *testing.T) {
	install := func(t *testing.T, name, body string) {
		t.Helper()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755))
		t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	}
	kept := func(t *testing.T, cacheDir, tool string) string {
		t.Helper()
		path := ownScript(t.Context(), cacheDir, tool)
		require.NotEmpty(t, path)
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		return string(data)
	}
	t.Run("completed by another program, which is not run for it", func(t *testing.T) {
		ran := filepath.Join(t.TempDir(), "ran")
		install(t, "aws_completer", "touch '"+ran+"'")
		assert.Equal(t, "complete -C aws_completer aws\n", kept(t, t.TempDir(), "aws"))
		assert.NoFileExists(t, ran)
	})
	t.Run("asked through the environment", func(t *testing.T) {
		install(t, "black", `echo "complete $_BLACK_COMPLETE"`)
		assert.Equal(t, "complete bash_source\n", kept(t, t.TempDir(), "black"))
	})
	t.Run("another version replaces the script", func(t *testing.T) {
		cacheDir := t.TempDir()
		install(t, "black", "echo complete one")
		assert.Equal(t, "complete one\n", kept(t, cacheDir, "black"))
		install(t, "black", "echo complete two, longer")
		assert.Equal(t, "complete two, longer\n", kept(t, cacheDir, "black"))
		files, err := os.ReadDir(filepath.Join(cacheDir, "completion-scripts/generated"))
		require.NoError(t, err)
		assert.Len(t, files, 1)
	})
	t.Run("something else than a script", func(t *testing.T) {
		install(t, "black", "echo usage")
		assert.Empty(t, ownScript(t.Context(), t.TempDir(), "black"))
	})
	t.Run("a failure is not remembered for long", func(t *testing.T) {
		cacheDir := t.TempDir()
		flag := filepath.Join(t.TempDir(), "works")
		install(t, "black", "[ -e '"+flag+"' ] && echo complete")
		assert.Empty(t, ownScript(t.Context(), cacheDir, "black"))
		require.NoError(t, os.WriteFile(flag, nil, 0o600))
		assert.Empty(t, ownScript(t.Context(), cacheDir, "black"))
		files, err := filepath.Glob(filepath.Join(cacheDir, "completion-scripts/generated/*"))
		require.NoError(t, err)
		require.Len(t, files, 1)
		before := time.Now().Add(-2 * retryAfter)
		require.NoError(t, os.Chtimes(files[0], before, before))
		assert.Equal(t, "complete\n", kept(t, cacheDir, "black"))
	})
	t.Run("killed, it is asked again", func(t *testing.T) {
		cacheDir := t.TempDir()
		install(t, "black", "kill -9 $$")
		assert.Empty(t, ownScript(t.Context(), cacheDir, "black"))
		assert.NoDirExists(t, filepath.Join(cacheDir, "completion-scripts/generated"))
	})
	t.Run("nowhere to keep it", func(t *testing.T) {
		install(t, "black", "echo complete")
		assert.Empty(t, ownScript(t.Context(), "", "black"))
		file := filepath.Join(t.TempDir(), "file")
		require.NoError(t, os.WriteFile(file, nil, 0o600))
		assert.Empty(t, ownScript(t.Context(), file, "black"))
	})
}

func TestScriptDirs(t *testing.T) {
	t.Setenv("BASH_COMPLETION_USER_DIR", "/user")
	t.Setenv("XDG_DATA_HOME", "relative")
	t.Setenv("XDG_DATA_DIRS", "/shared:also-relative")
	dirs := scriptDirs()
	assert.Equal(t, "/user/completions", dirs[0])
	assert.Contains(t, dirs, "/shared/bash-completion/completions")
	for _, dir := range dirs {
		assert.True(t, filepath.IsAbs(dir), dir)
	}
}

// After "--opt=" the word being completed is empty, as bash has it
func TestScriptCompleter_WordAfterASeparator(t *testing.T) {
	cacheDir := t.TempDir()
	installScript(t, cacheDir, "dirvana-fake-tool", `
_fake() { COMPREPLY=("cur=$2,prev=$3"); }
complete -F _fake dirvana-fake-tool
`)
	got, err := NewScriptCompleter(cacheDir).Complete(t.Context(), "dirvana-fake-tool", []string{"--opt="})
	require.NoError(t, err)
	assert.Equal(t, []Suggestion{{Value: "--opt=cur=,prev=--opt"}}, got)
}
