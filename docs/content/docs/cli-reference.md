---
title: "CLI Reference"
weight: 35
---

# CLI Reference

All commands accept the global `--log-level` flag (`debug`, `info`, `warn`, `error`;
also settable via `DIRVANA_LOG_LEVEL`). Print the version with `dirvana --version`.

## Setup & hooks

### `dirvana setup`

Automatically installs the shell hook for the detected shell, or the one named: `dirvana setup zsh`
(`--shell zsh` does the same).
Use `--uninstall` / `-u` to remove it.

```bash
dirvana setup
dirvana setup zsh
dirvana setup --uninstall
```

### `dirvana hook`

Prints the hook code for manual installation, if you prefer editing your RC file yourself.

```bash
dirvana hook --shell bash >> ~/.bashrc
```

## Authorization

### `dirvana allow [path]`

Authorizes a directory (default: current directory) so its config loads automatically.
It shows what the config defines, and what each alias that takes the place of a command will run.

The authorization is for the directory, whatever its config becomes. When the config changes
afterwards, by a `git pull` for instance, Dirvana loads it and tells you once, in the terminal,
what was added, changed or removed. Run `dirvana revoke` if you did not expect it.

If the effective configuration (inherited configs included) contains
`env: {sh: ...}` commands — which run automatically when the configuration
loads and on every `cd` — they are
shown and consented to in the same interaction. You will only be prompted
again when those commands change, or after an update that changes how
approvals are recorded. `--auto-approve-shell` skips the prompt
(useful for CI).

An authorization applies to the directory itself, not to the path used to
reach it: symlinks are resolved, so authorizing `~/work` when it points at
`/mnt/data/project` authorizes that project under either name. Repointing the
symlink elsewhere does not carry the authorization over — the new target is a
different directory, and has to be authorized on its own.

### `dirvana revoke [path]`

Removes authorization for a directory and invalidates its cache (including subdirectories).

### `dirvana list`

Lists all authorized directories, by the path their symlinks resolve to.

## Configuration

### `dirvana init`

Creates a commented sample `.dirvana.yml` in the current directory,
or the global config with `--global` / `-g`.

### `dirvana edit`

Opens the local (or `--global`) config in `$VISUAL`/`$EDITOR`, creating it if needed.

### `dirvana validate [config-file]`

Reports everything Dirvana would ignore or refuse in a configuration file. It applies the rules used to load it, so a file it accepts works as written. It also gives advice, marked 💡, that leaves the file valid: what to write instead of each `sh:`, and which functions try to change your shell.

### `dirvana schema [output-file]`

Prints (or writes with `--output`) the JSON Schema for editor integration.

## Environment

### `dirvana export`

Prints the shell code for the current directory (aliases, functions, env vars,
completion registration) plus the cleanup of what the previous export gave
this shell and the new one does not: aliases and functions are removed, and
environment variables get back the value they had before dirvana set them
(or are unset when they had none). Each shell keeps what dirvana defined in
it in the `DIRVANA_STATE` environment variable, so an alias removed from a
config file is still removed from the shell, and two shells never undo each
other's definitions.
This is what the shell hook evaluates on every directory change. While the same
configuration applies, it only runs the `env: {sh: ...}` commands again.
Everything is loaded when the configuration changes or its templates give
something else, and undone when you leave the last directory it applies to.

You rarely call it directly, except to reload everything, for instance after
changing a variable that a template reads:

```bash
eval "$(dirvana export)"
```

### `dirvana status`

Shows a full report: detected shell, hook installation, configuration hierarchy,
authorization state, merged aliases/functions/env and cache contents.

On a terminal it opens a foldable view — `↑↓` to move, `→`/`←` to unfold and
fold a section, `a` for all of them, `q` to leave. When something stands
between dirvana and a working shell, a Setup section says so and `⏎` applies
the fix without leaving the view.

Redirect it and the same report is printed at once, every section unfolded;
`--plain` forces that on a terminal too.

### `dirvana clean`

Removes the cache entries of the current directory hierarchy, or everything with `--all`.

## Internal commands

Two hidden commands exist for the generated shell code; they are not meant
to be called manually:

- `dirvana exec <alias> [args...]` — every generated alias wraps this; it
  resolves the alias (evaluating `when:`/`else:` conditions) and replaces the
  process with the resolved command.
- `dirvana completion [words...]` — called by the generated completion
  functions to produce suggestions.
