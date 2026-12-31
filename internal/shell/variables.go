package shell

import (
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/NikitaCOEUR/dirvana/internal/config"
)

// ownVariables are the variables a shell does not let anyone set, or stops
// working with. In zsh, such an error ends the generated code where it is:
// the rest is not loaded, and nothing can be unloaded any more.
// Prompts are there too: the shell runs the commands they hold each time it
// shows one, and as they are seldom exported, leaving the project could not
// give the user theirs back, nor dirvana's hook in PROMPT_COMMAND. So are
// MAILPATH, whose messages run the commands they hold, and TMOUT, which
// closes the shell.
var ownVariables = map[string][]string{
	Bash: {
		"BASHOPTS", "BASH_VERSINFO", "EUID", "FUNCNEST", "HISTCMD", "MAILPATH", "PPID", "PROMPT_COMMAND", "PS0", "PS1",
		"PS2", "PS4", "PWD", "SHELLOPTS", "TMOUT", "UID",
	},
	Zsh: {
		"ARGC", "EGID", "ERRNO", "EUID", "FUNCNEST", "GID", "HISTCMD", "LINENO", "MAILPATH", "PPID", "PWD", "TMOUT", "TRY_BLOCK_ERROR",
		"TRY_BLOCK_INTERRUPT", "TTYIDLE", "UID", "USERNAME", "ZSH_EVAL_CONTEXT", "ZSH_SUBSHELL", "status",
		"PROMPT", "PROMPT2", "PROMPT3", "PROMPT4", "PS1", "PS2", "PS3", "PS4", "RPROMPT", "RPROMPT2", "RPS1", "RPS2",
		"SPROMPT", "prompt",
		// Lists and tables, which take no plain value
		"aliases", "argv", "builtins", "cdpath", "chpwd_functions", "commands", "dirstack", "dis_aliases",
		"dis_builtins", "dis_functions", "dis_functions_source", "dis_galiases", "dis_patchars", "dis_reswords",
		"dis_saliases", "fignore", "fpath", "funcfiletrace", "funcsourcetrace", "funcstack", "functions",
		"functions_source", "functrace", "galiases", "history", "historywords", "jobdirs", "jobstates", "jobtexts",
		"keymaps", "mailpath", "manpath", "module_path", "modules", "nameddirs", "options", "parameters", "patchars",
		"path", "periodic_functions", "pipestatus", "precmd_functions", "preexec_functions", "psvar", "reswords",
		"saliases", "signals", "termcap", "terminfo", "userdirs", "usergroups", "watch", "widgets",
		"zsh_eval_context", "zsh_scheduled_events", "zshaddhistory_functions", "zshexit_functions",
	},
	Fish: {
		"FISH_VERSION", "PWD", "SHLVL", "_", "fish_kill_signal", "fish_killring", "fish_pid", "history", "hostname",
		"pipestatus", "status", "status_generation", "umask", "version",
	},
}

// numberVariables are those whose value the shell works out as arithmetic,
// where an index can hold a command: x[$(cmd)] would run on cd.
var numberVariables = map[string][]string{
	Bash: {"OPTIND", "RANDOM", "SRANDOM"},
	Zsh: {
		"BAUD", "COLUMNS", "DIRSTACKSIZE", "HISTSIZE", "KEYTIMEOUT", "LINES", "LISTMAX", "LOGCHECK", "MAILCHECK",
		"OPTIND", "PERIOD", "RANDOM", "REPORTMEMORY", "REPORTTIME", "SAVEHIST", "SECONDS", "SHLVL",
	},
}

var (
	plainNumber  = regexp.MustCompile(`^-?[0-9]+$`)
	validName    = regexp.MustCompile(config.NamePattern)
	validEnvName = regexp.MustCompile(config.EnvNamePattern)
)

// syntaxOf is the shell whose syntax is generated for the given one
func syntaxOf(shell string) string {
	if shell == Zsh || shell == Fish {
		return shell
	}
	return Bash
}

// RefusesVariable reports whether a variable cannot be set in the shell,
// whatever its value
func RefusesVariable(shell, name string) bool {
	return slices.Contains(ownVariables[syntaxOf(shell)], name)
}

// RefusesValue reports whether the shell must not be given this value: it
// would not take it as it is
func RefusesValue(shell, name, value string) bool {
	return NeedsNumber(shell, name) && !plainNumber.MatchString(value)
}

// NeedsNumber reports whether the shell evaluates what the variable is given
func NeedsNumber(shell, name string) bool {
	return slices.Contains(numberVariables[syntaxOf(shell)], name)
}

// Usable returns the state without what the shell would refuse to undo, or
// would run. An environment can hold any state, and an older dirvana recorded
// variables it could not set.
func (s State) Usable(shell string) State {
	invalid := func(name string) bool { return !validName.MatchString(name) }
	s.Aliases = slices.DeleteFunc(slices.Clone(s.Aliases), invalid)
	s.Functions = slices.DeleteFunc(slices.Clone(s.Functions), invalid)
	env := make(map[string]*string, len(s.Env))
	for name, origin := range s.Env {
		if !validEnvName.MatchString(name) || RefusesVariable(shell, name) {
			continue
		}
		if origin != nil && RefusesValue(shell, name, *origin) {
			origin = nil
		}
		env[name] = origin
	}
	s.Env = env
	lists := make(map[string][]string, len(s.Lists))
	for name, entries := range s.Lists {
		if validEnvName.MatchString(name) && !RefusesVariable(shell, name) && !NeedsNumber(shell, name) {
			lists[name] = entries
		}
	}
	s.Lists = lists
	return s
}

// UserEnv returns a variable as it is without dirvana. Where dirvana keeps
// its own files must not depend on a project: one setting XDG_DATA_HOME would
// otherwise bring its own list of allowed directories and approved commands.
func UserEnv(name string) string {
	return userEnv()(name)
}

// userEnv is UserEnv, reading the state once for any number of variables
func userEnv() func(name string) string {
	state, err := ParseState(os.Getenv(StateVar))
	if err != nil {
		return os.Getenv
	}
	return func(name string) string {
		if origin, ok := state.Env[name]; ok {
			if origin == nil {
				return ""
			}
			return *origin
		}
		return withoutEntries(os.Getenv(name), state.Lists[name])
	}
}

// UserEnviron is the environment of this process where the variables that can
// run code, PATH among them, are those of the user: what a TAB runs must not
// bring in a program or an option of the project
func UserEnviron() []string {
	var own []string
	value := userEnv()
	for _, name := range RunsCode {
		if value := value(name); value != "" {
			own = append(own, name+"="+value)
		}
	}
	return append(slices.DeleteFunc(os.Environ(), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return slices.Contains(RunsCode, name)
	}), own...)
}

func init() { config.UserEnv = UserEnv }
