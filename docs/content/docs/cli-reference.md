---
title: "Commands"
description: "Every dirvana subcommand."
weight: 44
---

# Commands

Every `dirvana` subcommand. `dirvana help <command>` lists its flags.

## Every day

### `dirvana init`

Writes a commented `.dirvana.yml` here, or your global config with `--global`.

### `dirvana edit`

Opens the config in `$VISUAL` or `$EDITOR`, and creates it if needed. `--global` opens yours.

### `dirvana validate [file]`

Reports everything dirvana would ignore or refuse in a file, with the rules used to load it. Lines marked 💡 are advice, and leave the file valid.

### `dirvana status`

Shows the shell, the hook, the files that apply, and everything they define.

In a terminal it is a view you can fold: <kbd>↑</kbd> <kbd>↓</kbd> to move, <kbd>→</kbd> <kbd>←</kbd> to unfold and fold, <kbd>a</kbd> for everything, <kbd>q</kbd> to leave. When the setup has a problem, <kbd>Enter</kbd> on it applies the fix. Redirected, or with `--plain`, it is printed at once.

## Trust

### `dirvana allow [path]`

Lets the config of a directory load, and shows what it defines. [Security](../security) says how to read it.

If configs hold [`sh` commands](../configuration#sh-on-its-way-out), they are shown for a second approval. `--auto-approve-shell` gives it without asking, for CI.

### `dirvana revoke [path]`

Takes it back, and forgets what was cached for the directory and those inside.

### `dirvana list`

Lists the directories you allowed, by their real path.

## Setup

### `dirvana setup [shell]`

Installs the hook for the shell you use, or for the one you name. `--uninstall` removes it.

### `dirvana hook`

Prints the hook, for those who edit their rc file themselves: `dirvana hook --shell bash`.

### `dirvana schema [file]`

Prints the JSON Schema of the config, or writes it to a file.

### `dirvana clean`

Empties the cache for this directory, its parents included. `--all` empties it whole.

## Behind the scenes

### `dirvana export`

Prints the shell code that loads what applies here, and undoes what no longer does. The hook evaluates it on every `cd`. You need it to reload without moving:

```bash
eval "$(dirvana export)"
```

### `dirvana exec <alias> [args…]`

Runs an alias or a function. Every one dirvana defines calls it. It also works in a script, where aliases do not.

### `dirvana completion [words…]`

Prints suggestions. Your shell calls it when you press <kbd>Tab</kbd>.

## Environment

| Variable | |
|---|---|
| `DIRVANA_ENABLED=false` | Turns dirvana off in this shell. |
| `DIRVANA_LOG_LEVEL` | `debug`, `info`, `warn` or `error`, as `--log-level`. |
| `DIRVANA_SHELL` | The shell to write code for. The hook sets it. |
