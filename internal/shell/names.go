package shell

import "slices"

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

// Refuses reports whether the shell keeps name for itself, so that nothing
// can be defined under it
func Refuses(shell, name string) bool {
	return shell == Fish && slices.Contains(fishReserved, name)
}
