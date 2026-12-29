package shell

import "strings"

// Executable returns the executable name for the given shell type.
// The shell constants are the executable names, so this only has to
// reject anything unknown.
func Executable(shellType string) string {
	switch shellType {
	case Bash, Zsh, Fish:
		return shellType
	default:
		// Detect always returns at least Bash, but keep bash as fallback for safety
		// Note: sh (dash/busybox) is not supported as it doesn't support required flags
		return Bash
	}
}

// invokeFlags returns the optimization flags for the given shell type
func invokeFlags(shellType string) []string {
	switch shellType {
	case Fish:
		return []string{"--no-config"}
	case Bash:
		return []string{"--norc", "--noprofile"}
	case Zsh:
		return []string{"--no-rcs"}
	default:
		return []string{}
	}
}

// argSyntax returns the positional-argument syntax for the given shell type
func argSyntax(shellType string) string {
	if shellType == Fish {
		return " $argv"
	}
	return ` "$@"`
}

// needsExtraShellArg returns true if the shell needs an extra shell argument in argv
func needsExtraShellArg(shellType string) bool {
	return shellType != Fish
}

// BuildArgs builds the argument list to execute command through the given
// shell, with args appended to it: "kubectl" run with "get pods" is
// kubectl get pods.
func BuildArgs(shellExec, shellType, command string, args []string) []string {
	if len(args) > 0 {
		// A block scalar (command: |) ends with a newline, after which the
		// arguments would be a command of their own
		command = strings.TrimRight(command, "\r\n")
		command += argSyntax(shellType)
	}
	return BuildScriptArgs(shellExec, shellType, command, args)
}

// BuildScriptArgs builds the argument list to run script through the given
// shell with args as its positional parameters ($1... in bash and zsh,
// $argv in fish), the way a function body reads them.
func BuildScriptArgs(shellExec, shellType, script string, args []string) []string {
	argv := append([]string{shellExec}, invokeFlags(shellType)...)
	argv = append(argv, "-c", script)
	if len(args) == 0 {
		return argv
	}
	if needsExtraShellArg(shellType) {
		argv = append(argv, shellExec) // bash/zsh: $0
	} else {
		argv = append(argv, "--") // fish: end-of-options marker
	}
	return append(argv, args...)
}
