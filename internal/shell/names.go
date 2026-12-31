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

// RunsCode has the variables through which the shell, the programs or the
// dynamic linker run what the variable names
var RunsCode = []string{
	"BASH_ENV", "BASH_LOADABLES_PATH", "BROWSER", "CDPATH", "DYLD_INSERT_LIBRARIES", "DYLD_LIBRARY_PATH", "EDITOR", "ENV", "FPATH", "GIT_ASKPASS",
	"GIT_CONFIG", "GIT_CONFIG_COUNT", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_SYSTEM", "GIT_EDITOR", "GIT_EXEC_PATH",
	"GIT_EXTERNAL_DIFF", "GIT_PAGER", "GIT_PROXY_COMMAND", "GIT_SEQUENCE_EDITOR", "GIT_SSH", "GIT_SSH_COMMAND", "IFS",
	"HOME", "JAVA_TOOL_OPTIONS", "LD_AUDIT", "LD_LIBRARY_PATH", "LD_PRELOAD", "LESSCLOSE", "LESSOPEN", "MANPAGER", "MODULE_PATH",
	"NODE_OPTIONS", "NODE_PATH", "PAGER", "PATH", "PERL5LIB", "PERL5OPT", "PROMPT", "PROMPT2", "PROMPT3", "PROMPT4", "PROMPT_COMMAND", "PS0", "PS1",
	"PS2", "PS3", "PS4", "PYTHONPATH", "PYTHONSTARTUP", "RPROMPT", "RPROMPT2", "RPS1", "RPS2", "RUBYLIB", "RUBYOPT", "RUSTC_WRAPPER", "SPROMPT", "SSH_ASKPASS",
	"SUDO_EDITOR", "VISUAL", "XDG_CONFIG_HOME", "ZDOTDIR", "fish_complete_path", "fish_function_path", "fish_user_paths",
	"prompt",
}
