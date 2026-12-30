package shell

import (
	"slices"
	"strings"
)

// builtins are commands no search of $PATH finds everywhere, and that a
// config could take the place of
var builtins = []string{
	"[", "alias", "bg", "builtin", "cd", "command", "echo", "eval", "exec", "exit", "export", "false", "fg", "history",
	"jobs", "kill", "local", "popd", "printf", "pushd", "pwd", "read", "return", "set", "shift", "source", "test",
	"trap", "true", "type", "ulimit", "umask", "unset", "wait",
}

// IsBuiltin reports whether name is a command of the shell itself
func IsBuiltin(name string) bool {
	return slices.Contains(builtins, name)
}

// fishReserved are the names fish refuses for a function, with an error
var fishReserved = []string{
	"[", "_", "and", "argparse", "begin", "break", "builtin", "case", "command", "continue", "else", "end", "eval",
	"exec", "for", "function", "if", "not", "or", "read", "return", "set", "status", "string", "switch", "test",
	"time", "while",
}

// shellWords are what bash and zsh code is made of, dirvana's own included. As
// an alias, "if" breaks every line the shell reads from then on; "cd" or
// "unset" could no longer do their work, leaving the project being one.
var shellWords = []string{
	"alias", "autoload", "builtin", "case", "cd", "command", "compdef", "complete", "declare", "do", "done", "elif",
	"else", "end", "esac", "eval", "exit", "export", "fi", "for", "foreach", "function", "if", "in", "local", "printf",
	"repeat", "return", "select", "set", "shift", "source", "then", "true", "typeset", "unalias", "unset", "until",
	"while",
}

// fishWords are the functions and builtins fish itself, and dirvana in it,
// would stop working without
var fishWords = []string{"cd", "commandline", "complete", "contains", "count", "echo", "emit", "exit", "false", "functions", "isatty", "math", "printf", "source", "true", "type"}

// calledByShell are the functions bash and zsh call by themselves: when the
// directory changes, before a prompt, for a command that does not exist...
var calledByShell = []string{
	"chpwd", "command_not_found_handle", "command_not_found_handler", "periodic", "precmd", "preexec",
	"zsh_directory_name", "zshaddhistory", "zshexit",
}

// Refuses reports whether the shell needs name for itself, so that nothing
// is defined under it
func Refuses(shell, name string) bool {
	// Completion and prompts call functions named so: one of a project would
	// run on a TAB or on a cd
	if strings.HasPrefix(name, "_") {
		return true
	}
	if shell == Fish {
		return slices.Contains(fishReserved, name) || slices.Contains(fishWords, name) || strings.HasPrefix(name, "fish_")
	}
	return slices.Contains(shellWords, name) || slices.Contains(calledByShell, name) || strings.HasPrefix(name, "TRAP")
}
