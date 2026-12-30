package cli

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/NikitaCOEUR/dirvana/internal/shell"
)

func TestExport_LeavesOutValuesNoProgramStartsWith(t *testing.T) {
	env := newTestEnv(t)
	long := strings.Repeat("x", shell.MaxValue+1)
	env.writeConfig(t, "env:\n  LONG: "+long+"\n  SHORT: y\n  PATH: {prepend: [/"+long+"]}\n")
	env.allowShown(t)
	told := watchTerminal(t)
	out := captureStdout(t, func() { require.NoError(t, Export(env.exportParams(""))) })
	assert.Contains(t, out, "SHORT")
	assert.NotContains(t, out, long)
	message := told()
	assert.Contains(t, message, "variable LONG left out")
	assert.Contains(t, message, "variable PATH left out")
}

// The names a session must take back are kept in one variable: when they do
// not fit, nothing may be loaded, and what was is taken back
func TestExport_LoadsNothingWhenTheNamesDoNotFit(t *testing.T) {
	env := newTestEnv(t)
	t.Setenv("DIRVANA_SHELL", "bash")
	t.Setenv(shell.StateVar, shell.State{Aliases: []string{"before"}}.Value())
	var config strings.Builder
	config.WriteString("aliases:\n")
	for i := range 6000 {
		fmt.Fprintf(&config, "  n%x: ls\n", sha256.Sum256(fmt.Append(nil, i)))
	}
	env.writeConfig(t, config.String())
	env.allowShown(t)
	told := watchTerminal(t)
	out := captureStdout(t, func() { require.NoError(t, Export(env.exportParams(""))) })
	assert.Contains(t, told(), "too many names")
	assert.Equal(t, []string{"before"}, unaliased(out))
	assert.Less(t, len(out), 10_000)
}

func TestExec_TooLongToStart(t *testing.T) {
	env := newTestEnv(t)
	env.writeConfig(t, "aliases: {a: echo}\n")
	env.allow(t)
	stubExecve(t)
	execve = func(string, []string, []string) error { return syscall.E2BIG }
	err := Exec(ExecParams{CachePath: env.CachePath, AuthPath: env.AuthPath, LogLevel: "error", Alias: "a"})
	assert.ErrorContains(t, err, "too long with its arguments")
}

func TestVariablesTheShellDoesNotTake(t *testing.T) {
	env := newTestEnv(t)
	t.Setenv("DIRVANA_SHELL", "bash")
	env.writeConfig(t, `env:
  A: kept
  OPTIND: "3"
  PROMPT_COMMAND: cmd
  RANDOM: x[$(cmd)]
  SRANDOM: {sh: echo 1}
  UID: {prepend: [x]}
`)
	shown := env.allowShown(t)
	assert.Contains(t, shown, "PROMPT_COMMAND is left out: bash keeps this variable for itself\n")
	assert.Contains(t, shown, "RANDOM is left out: bash only takes a plain number there\n")
	assert.NotContains(t, shown, "OPTIND is left out")

	told := watchTerminal(t)
	params := env.exportParams("")
	out := captureStdout(t, func() { require.NoError(t, Export(params)) })
	assert.Contains(t, out, "export A='kept'")
	assert.Contains(t, out, "export OPTIND='3'")
	message := told()
	for _, name := range []string{"PROMPT_COMMAND", "RANDOM", "UID"} {
		assert.Contains(t, message, "variable "+name+" left out")
		assert.NotContains(t, out, "export "+name+"=")
	}
}
