---
title: "Templates"
description: "Values worked out from where you are, without running a command."
weight: 42
---

# Templates

Values worked out from where you are, without running a command.

```yaml
env:
  PROJECT_NAME: "{{ base .DIRVANA_DIR }}"
```

Templates are [Go templates](https://pkg.go.dev/text/template) with the [Sprig functions](https://masterminds.github.io/sprig/). They work in variables, `prepend` entries, aliases, conditions and functions.

## The two directories

| | |
|---|---|
| `{{ .DIRVANA_DIR }}` | The directory of the file the template is written in. |
| `{{ .USER_WORKING_DIR }}` | The directory you are in. It changes on every `cd`. |

A child project that inherits a value from its parent gets the parent's directory in it:

```yaml {filename="~/shop/.dirvana.yml"}
env:
  SHOP_ROOT: "{{ .DIRVANA_DIR }}"   # ~/shop, in ~/shop/api too
```

## Useful functions

In `~/work/my-shop`:

| Template | Gives |
|---|---|
| `{{ base .DIRVANA_DIR }}` | `my-shop` |
| `{{ dir .DIRVANA_DIR }}` | `/home/you/work` |
| `{{ base .DIRVANA_DIR \| upper }}` | `MY-SHOP` |
| `{{ base .DIRVANA_DIR \| replace "-" "_" }}` | `my_shop` |
| `{{ .DIRVANA_DIR \| sha256sum \| trunc 8 }}` | eight characters unique to this project |
| `{{ env "HOME" }}` | your home directory |

YAML needs quotes around a value that starts with `{{`. Use single ones when the template has double quotes inside:

```yaml
env:
  KUBECONFIG: '{{ env "HOME" }}/.kube/{{ base .DIRVANA_DIR }}'
```

## Always from the root

```yaml
aliases:
  build: cd "{{ .DIRVANA_DIR }}" && make build
```

The alias runs in a process of its own, so you stay where you are.

## Templates meant for other tools

A string that uses a key dirvana does not define is left exactly as written:

```yaml
aliases:
  dps: docker ps --format "{{.Names}}"
```

The same goes for a string that is not a valid template.

## Limits

Templates are worked out on a `cd`, so they cannot reach the network (`getHostByName` is refused), and give at most 1 MB. A file that takes more than two seconds to read is not loaded, and dirvana says why.
