---
title: "Recipes"
description: "Ready-made dirvana configs for Python, Node, Go, Kubernetes, Docker, Terraform, secrets and monorepos."
weight: 25
---

# Recipes

Copy one, change the names, run `dirvana allow`. Longer versions are in [`examples/`](https://github.com/NikitaCOEUR/dirvana/tree/main/examples).

## Python, without activate

```yaml
env:
  VIRTUAL_ENV: "{{ .DIRVANA_DIR }}/.venv"
  PATH:
    prepend: [.venv/bin]

aliases:
  t: pytest
  sync: python3 -m venv .venv && .venv/bin/pip install -r requirements.txt
```

Entering the project is `activate`, leaving it is `deactivate`. Run `sync` once to create the virtualenv.

If you still activate one by hand inside the project, run `deactivate` before you leave: it puts back the `PATH` it found on activation, with dirvana's entries in it.

## Node, without npx

```yaml
env:
  PATH:
    prepend: [node_modules/.bin]

aliases:
  dev: vite --port 4000
  t: vitest
```

Every tool the project installs is a command, at the version the project pins.

## Go, with the project's own tools

```yaml
env:
  GOBIN: "{{ .DIRVANA_DIR }}/bin"
  PATH:
    prepend: [bin]

aliases:
  t: go test ./...
  tools: go install tool
```

`go install` puts binaries in the project's `bin/`, and the shell finds them there first.

## Kubernetes, never on the wrong cluster

One kubeconfig per project, created the first time you need it:

```yaml
env:
  KUBECONFIG: '{{ env "HOME" }}/.kube/{{ base .DIRVANA_DIR }}'

aliases:
  k:
    command: kubectl
    when:
      file: "$KUBECONFIG"
    else: ./scripts/kubeconfig.sh > "$KUBECONFIG" && kubectl
```

For one per directory, `prod/` and `staging/` for instance, name it after the directory you are in. It changes on every `cd`:

```yaml
env:
  KUBECONFIG: '{{ env "HOME" }}/.kube/{{ .USER_WORKING_DIR | sha256sum | trunc 8 }}'
```

## Docker Compose

```yaml
env:
  COMPOSE_PROJECT_NAME: "{{ base .DIRVANA_DIR }}"

aliases:
  up: docker compose up -d
  down: docker compose down
  dc: docker compose

functions:
  logs: docker compose logs -f --tail=100 "${1:-web}"
  into: docker compose exec "$1" "${2:-sh}"
```

`into web` opens a shell in the web container.

## Terraform behind a wrapper

```yaml
aliases:
  tf:
    command: task terraform --
    completion: terraform

env:
  TF_LOG: info
```

You run the wrapper, and <kbd>Tab</kbd> completes as `terraform` does.

## A secret, only where it is used

```yaml
functions:
  deploy: |
    TOKEN="$(op read op://team/deploy/token)" ./scripts/deploy.sh "$@"
```

The secret is read when you type `deploy`, and nothing else in your session sees it.

## The current commit in a build

```yaml
aliases:
  image: docker build --build-arg COMMIT="$(git rev-parse --short HEAD)" .
```

Work it out in the alias, not in a variable: it is then right after a `git checkout` too.

## A monorepo

```yaml {filename="~/shop/.dirvana.yml"}
env:
  SHOP_ROOT: "{{ .DIRVANA_DIR }}"
  PATH:
    prepend: [bin]

aliases:
  up: docker compose up -d
```

```yaml {filename="~/shop/api/.dirvana.yml"}
env:
  PATH:
    prepend: [bin]

aliases:
  up: docker compose up -d api
  t: go test ./...
```

In `api/`, `up` starts the API alone, `t` runs its tests, and `PATH` starts with `api/bin`, then `bin`. Back in `shop/`, `up` starts everything again. [How configs merge](../configuration#how-files-merge) has the details.

## Run from anywhere in the project

```yaml
functions:
  at-root: cd "{{ .DIRVANA_DIR }}" && "$@"

aliases:
  build: cd "{{ .DIRVANA_DIR }}" && make build
```

An alias or a function runs in a process of its own: you stay where you are.

## In CI, or in a script

There is no hook there, so load the environment yourself:

```bash
dirvana allow --auto-approve-shell .
eval "$(dirvana export)"
```

Variables apply to what follows. In a script, bash does not expand aliases: call them with `dirvana exec up`.
