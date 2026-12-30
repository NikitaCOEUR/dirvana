---
title: "Configuration"
description: "Everything a .dirvana.yml can hold: aliases, functions, variables, prepend, and how files merge."
weight: 30
---

# Configuration

Everything a `.dirvana.yml` can hold, and how several of them add up.

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/NikitaCOEUR/dirvana/main/schema/dirvana.schema.json

aliases:
  t: go test ./...
  k:
    command: kubecolor
    completion: kubectl

functions:
  backup: tar -czf "$1.tar.gz" "$1"

env:
  LOG_LEVEL: debug
  PROJECT_ROOT: "{{ .DIRVANA_DIR }}"
  PATH:
    prepend: [bin]

local_only: false
ignore_global: false
```

The first line gives editors that speak the YAML language server completion and checks. With another setup, `dirvana schema` prints the JSON Schema.

## Files

A project has a `.dirvana.yml`, `.dirvana.yaml`, `.dirvana.toml` or `.dirvana.json`. When a directory has several, the first in this order is read.

Yours is `~/.config/dirvana/global.yml`. It adds to every project you have allowed, and needs no `dirvana allow` itself. Outside a project it does nothing: what you want everywhere belongs in your rc file.

### How files merge

From the top down: the global file, then each directory's from the root to where you are. Where two define the same name, the deeper one wins, except `prepend`, whose entries add up.

| Key | Effect |
|---|---|
| `local_only: true` | The parent directories' files do not count. The global one still does. |
| `ignore_global: true` | The global file does not count. |

## Aliases

What you type after the alias goes at the end of its command.

```yaml
aliases:
  gs: git status
  build: go build -o bin/app ./cmd
```

The long form has more to say:

| Field | |
|---|---|
| `command` | What runs. |
| `completion` | The command whose completion to use, when it is not the one that runs. `false` turns completion off. |
| `when`, `else` | A condition, and what runs when it does not hold. See [Conditional aliases](../advanced/conditional-aliases). |

## Functions

Use one when the arguments go anywhere but at the end: `$1`, `$2`, `$@` (`$argv` in fish).

```yaml
functions:
  backup: |
    stamp=$(date +%Y%m%d_%H%M%S)
    tar -czf "$1-$stamp.tar.gz" "$1"
```

- It is written for your shell. `$1` and `if … fi` do not work in fish.
- It can call the other functions and aliases of the config, not those of your rc file.
- To run the program a function is named after, write `command NAME`.

> [!IMPORTANT]
> A function runs in a process of its own, as an alias does. A `cd` or an `export` in it does not reach your shell. One that must, such as `mkcd`, belongs in your rc file. `dirvana validate` points at those.

## Variables

```yaml
env:
  LOG_LEVEL: debug
  PROJECT_NAME: "{{ base .DIRVANA_DIR }}"
```

A value is a plain string, or a [template](../advanced/templates) worked out from where you are, without running anything. When you leave, the variable gets back the value it had.

Names starting with `DIRVANA_` or `__dirvana` are reserved, and ignored.

### Adding to `PATH`

`prepend` puts entries in front of a list, and takes back those same entries when you leave, whatever else changed in it meanwhile.

```yaml
env:
  PATH:
    prepend: [bin, node_modules/.bin]
```

- A relative entry starts from the directory of the file. `~` is not expanded: write `{{ env "HOME" }}`.
- A child project's entries go in front of its parent's. A plain value replaces the whole variable.
- A directory that does not exist yet is added anyway. `dirvana status` shows it as missing.
- It works for any list separated by `:`, such as `PKG_CONFIG_PATH`. Avoid it for one that means something when unset, such as `MANPATH`: setting it hides the system's own list.

### When a value needs a command

Run the command where its result is used, in an alias or a function. The value is then always current, and a `cd` runs nothing:

```yaml
aliases:
  image: docker build --build-arg COMMIT="$(git rev-parse --short HEAD)" .
```

The [recipes](../recipes) do it for kubeconfigs and secrets.

### `sh`, on its way out

> [!WARNING]
> A future major version will remove `sh`. `dirvana validate` and `dirvana status` tell you what to write instead of each one.

```yaml
env:
  CLUSTER:
    sh: ./scripts/current-cluster.sh
```

The command runs when the config loads, and again on every `cd` while it applies. It is the only thing dirvana runs without you typing it, so it needs an approval of its own, asked again when the commands change.

A command with a syntax error is reported, and its variable is as it was before the project. The rest of the config still loads.

## Checking a file

```bash
dirvana validate
```

It applies the rules used to load the file, so one it accepts works as written. Lines marked 💡 are advice: the file is valid without following them.

## Names your shell keeps

Some names cannot be defined: your shell would stop working without its own `if`, `cd`, `export` or `source`. An alias or a function with such a name is left out, and `dirvana allow` tells you.

Fish keeps a few more, such as `test`, `read`, `echo` and `status`. If your team mixes shells, prefer `t` to `test`.
