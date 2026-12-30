---
title: "Configuration"
weight: 30
---

# Configuration Reference

Complete reference for Dirvana configuration files.

---

## Configuration Files

Dirvana supports two types of configuration files:

1. **Global config**: `~/.config/dirvana/global.yml` - Applied to all projects
2. **Local configs**: `.dirvana.yml` in project directories - Project-specific settings

> [!NOTE]
> Configuration files are merged in this order: **global → root → parent → current directory** (child configs override parent values).

### Supported formats

Local configs can be written in YAML, TOML or JSON. The first file found in
this order wins: `.dirvana.yml`, `.dirvana.yaml`, `.dirvana.toml`, `.dirvana.json`.
All examples in this documentation use YAML; see
[`examples/`](https://github.com/NikitaCOEUR/dirvana/tree/main/examples) in the
repository for the equivalent TOML and JSON files.

---

## Basic Structure

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/NikitaCOEUR/dirvana/main/schema/dirvana.schema.json

# Aliases
aliases:
  ll: ls -lah
  k:
    command: kubectl
    completion: kubectl

# Functions
functions:
  backup: |
    tar -czf "$1.tar.gz" "$1"

# Environment variables
env:
  PROJECT_NAME: myproject
  PROJECT_ROOT: "{{ .DIRVANA_DIR }}"

# Flags
local_only: false      # Don't merge with parent configs
ignore_global: false   # Don't merge with global config
```

---

## Aliases

### Simple Aliases

```yaml
aliases:
  ll: ls -lah
  gs: git status
  build: go build -o bin/app ./cmd
```

### Aliases with Auto-Completion

```yaml
aliases:
  k:
    command: kubectl
    completion: kubectl  # Inherits kubectl completion!

  g:
    command: git
    completion: git

  tf:
    command: terraform
    completion: terraform
```

---

## Functions

Define commands that place their arguments themselves, with `$1` or `$@` (`$argv` in fish). An alias always gets them at its end.

```yaml
functions:
  # Greeting function
  greet: |
    echo "Hello, $1!"

  # Complex function
  backup: |
    timestamp=$(date +%Y%m%d_%H%M%S)
    tar -czf "backup_${timestamp}.tar.gz" "$1"
    echo "Backup created!"
```

A function runs in a process of its own, as an alias does: a `cd` or an `export` in it does not change your shell. Define those that must, such as `mkcd`, in your shell's rc file; `dirvana validate` points at them. A function can call the other functions and aliases of the configuration, not those of your rc file. To run the program that a function or alias is named after, write `command NAME`.

---

## Environment Variables

### Static Values

```yaml
env:
  PROJECT_NAME: myproject
  LOG_LEVEL: debug
  TF_LOG: info
```

### Computed Values

[Templates](../advanced/templates) compute a value without running anything:

```yaml
env:
  PROJECT_NAME: "{{ base .DIRVANA_DIR }}"

  # Differs in each directory: computed again on every cd
  KUBECONFIG: '{{ env "HOME" }}/.kube/{{ .USER_WORKING_DIR | sha256sum | trunc 8 }}'
```

### Adding to `PATH`

`prepend` puts entries in front of a list, and takes back those same entries when you leave, whatever else changed in the variable meanwhile:

```yaml
env:
  PATH:
    prepend: [bin, node_modules/.bin]
```

- A relative entry starts from the directory of the configuration file. Templates work, `~` does not: write `{{ env "HOME" }}`.
- The entries of a child project go in front of its parent's, instead of replacing them. A plain value or `sh` still replaces the variable.
- A directory that does not exist is added anyway, for the day it does. `dirvana status` shows it as missing.
- It works for any variable whose entries are separated by `:`, such as `PKG_CONFIG_PATH`. Avoid it for one that means something when unset, such as `MANPATH`: setting it hides the system's own list.

This is all a virtualenv needs, with nothing to activate:

```yaml
env:
  VIRTUAL_ENV: "{{ .DIRVANA_DIR }}/.venv"
  PATH:
    prepend: [.venv/bin]
```

If you do activate one by hand inside a project, deactivate it before leaving: `deactivate` puts back the `PATH` it found there.

### Reserved Names

Names starting with `DIRVANA_` or `__dirvana` are reserved: Dirvana ignores them in a config, and `dirvana validate` reports them.

### When You Need a Command

Run it where its result is used, in an alias or a function. The value is then always current, nothing runs on `cd`, and a secret does not stay in your session:

```yaml
aliases:
  image: docker build --build-arg COMMIT="$(git rev-parse --short HEAD)" .

  # Creates the file the first time
  k:
    command: kubectl
    when:
      file: "$KUBECONFIG"
    else: ./scripts/kubeconfig.sh > "$KUBECONFIG" && kubectl

functions:
  branch: git rev-parse --abbrev-ref HEAD

  deploy: |
    TOKEN="$(op read op://team/deploy/token)" ./scripts/deploy.sh "$@"
```

### Shell Commands (`sh`)

> [!WARNING]
> Prefer a template, `prepend` or an alias: `dirvana validate` and `dirvana status` say which for each command. `sh` is the only thing Dirvana runs without you typing it, so it needs an approval of its own, asked again whenever the commands change. It is planned to go away.

```yaml
env:
  CLUSTER:
    sh: ./scripts/current-cluster.sh
```

The command runs when the configuration is loaded and on every `cd` while it applies. One that cannot be parsed is reported and leaves its variable alone; the rest of the configuration still loads.

### Template Variables

```yaml
env:
  # Directory where .dirvana.yml is located
  PROJECT_ROOT: "{{.DIRVANA_DIR}}"

  # Extract directory name
  PROJECT_NAME: "{{.DIRVANA_DIR | base}}"

  # Build paths
  BUILD_DIR: "{{.DIRVANA_DIR}}/build"

  # Generate unique ID
  PROJECT_ID: "{{.DIRVANA_DIR | sha256sum | trunc 8}}"
```

See [Template Variables](advanced/templates) for more details.

---

## Configuration Flags

### `local_only`

Prevent merging with parent directory configurations. The global configuration still applies; combine with `ignore_global` to drop it too:

```yaml
local_only: true
```

### `ignore_global`

Ignore global configuration:

```yaml
ignore_global: true
```

---

## Commands Reference

### dirvana init

Create a sample configuration file:
```bash
dirvana init
```

### dirvana edit

Open/create configuration in your editor:
```bash
dirvana edit
```

### dirvana validate

Validate configuration file:
```bash
dirvana validate
dirvana validate /path/to/.dirvana.yml
```

### dirvana status

Show current configuration status:
```bash
dirvana status
```

### dirvana allow / revoke

Manage authorization:
```bash
dirvana allow                # Authorize current directory
dirvana revoke               # Revoke authorization
dirvana list                 # List authorized projects
```

---

## IDE Integration

Enable auto-completion and validation:

### YAML Language Server

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/NikitaCOEUR/dirvana/main/schema/dirvana.schema.json
```

### VS Code

Add to `.vscode/settings.json`:

```json
{
  "yaml.schemas": {
    "https://raw.githubusercontent.com/NikitaCOEUR/dirvana/main/schema/dirvana.schema.json": [
      ".dirvana.yml"
    ]
  }
}
```

### Generate Schema Locally

```bash
dirvana schema -o .vscode/dirvana.schema.json
```

---

## Next Steps

{{< button relref="/docs/advanced" >}}Advanced Features{{< /button >}}
