---
title: "How it works"
description: "What dirvana does on a cd, when you run an alias, and when you leave."
weight: 35
---

# How it works

What happens on a `cd`, on a command, and on the way out.

{{< walk >}}

## On a cd

`dirvana setup` puts a small hook in your shell. When the directory changes, the hook runs `dirvana export` and evaluates what it prints. Dirvana then:

1. looks for config files, from the root down to where you are, and keeps those you have allowed;
2. merges them, the deepest last;
3. prints the shell code for what is new, and for undoing what no longer applies.

If the same configs still apply, a `cd` inside the project defines nothing again. Only values that depend on the directory change.

Parsed configs are cached, and the cache is checked against the files each time: an edit counts from the next `cd`.

## On a command

Dirvana does not define your alias itself. It defines a wrapper by that name:

{{< call >}}

`dirvana exec` finds the alias in the configs of the current directory, checks its [condition](../advanced/conditional-aliases), and becomes the command: no process stays in between, and signals and exit codes are the command's own.

So the text of a config never becomes code in your shell. A broken function breaks when you call it, not when you enter the directory. It is also why a function cannot change your shell.

## On the way out

Each shell keeps, in a variable named `DIRVANA_STATE`, what dirvana defined in it. Leaving undoes exactly that:

- aliases and functions are removed;
- a variable gets back the value it had, or is unset if it had none;
- from a `prepend` list, only dirvana's entries are taken out.

Two terminals never undo each other's work, and an alias you removed from the file is removed from the shell too.

## What it does not do

**It does not install anything.** It makes the project's tools reachable. Getting them is the work of `npm`, `uv`, `mise`, `aqua` and the like, and they go well together.

**It does not isolate libraries.** `python -m venv` or `node_modules` does that. Dirvana replaces `activate`, not the virtualenv.

**It does not follow you into programs.** Variables are inherited by what you start. Aliases and functions exist in your interactive shell only, so scripts keep running the real commands.
