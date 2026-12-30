---
title: "Conditional aliases"
description: "Check something before a command runs, and say what to do otherwise."
weight: 41
---

# Conditional aliases

Check something before a command runs, and say what to do otherwise.

```yaml
aliases:
  dev:
    command: npm run dev
    when:
      dir: node_modules
    else: npm install && npm run dev
```

The condition is checked each time you type the alias. What you type after it goes to whichever command runs.

## Conditions

| Condition | Holds when |
|---|---|
| `file: package.json` | the file exists |
| `dir: node_modules` | the directory exists |
| `var: AWS_PROFILE` | the variable is set and not empty |
| `command: docker` | the command is in `PATH` |

Paths can use variables (`file: "$KUBECONFIG"`) and [templates](../templates). A relative path starts from where you are, so write `{{ .DIRVANA_DIR }}/package.json` to check at the root of the project.

A key that is not in this table is an error, not a condition ignored: the alias refuses to run.

## Several at once

With `all`, each must hold. With `any`, one is enough. They nest:

```yaml
aliases:
  deploy:
    command: ./deploy.sh
    when:
      all:
        - var: AWS_PROFILE
        - command: aws
        - any:
            - file: .env.production
            - file: .env
```

## Without an else

The alias does not run, and says why:

```console
$ deploy
Error: condition not met for alias 'deploy':
  - environment variable 'AWS_PROFILE' is not set or empty
```

## Create what is missing

`else` can prepare the ground, then run the command:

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

Your arguments go at the end of `else`, so end it with the command that takes them.

## Say it once

YAML anchors share a condition between aliases. Dirvana ignores top-level keys it does not know, so you can keep them in one, here `conditions`:

```yaml
conditions:
  ready: &ready
    file: "$KUBECONFIG"

aliases:
  k:
    command: kubectl
    when: *ready
  h:
    command: helm
    when: *ready
```
