---
title: "Auto-Completion"
weight: 43
---

# Auto-Completion

Dirvana aliases can inherit auto-completion from existing commands.

---

## Basic Completion

Use the `completion` field to inherit completion from another command:

```yaml
aliases:
  k:
    command: kubecolor
    completion: kubectl # Inherits kubectl completion

  kust: kustomize    # Native Inherits kustomize completion

  kubectl:            # Too lazy to set up completion for the kubectl command?
    command: kubectl  # No problem — just declare the command as is, and Dirvana will take care of the rest!

  tf:
    command: task terraform -- # Use terraform with task as wrapper
    completion: terraform      # And benefit from terraform completion
```

Now when you type:
```bash
k get <TAB>
# Shows: pods, services, deployments, ...
```

---

## How It Works

When you set `completion: kubectl`, Dirvana:
1. Detects your shell (Bash, Zsh or Fish)
2. In Zsh and Fish, reuses the completion the shell already has for `kubectl`
3. Otherwise, and always in Bash, answers itself, as described [below](#how-a-commands-completion-is-found)

---

## Supported Commands

Auto-completion works for commands with built-in completion support (Cobra CLI, urfave/cli, etc.) or those in the Dirvana completion registry.:

- **kubectl** - Kubernetes resources
- **git** - Branches, files, remotes
- **terraform** - Workspaces, resources
- **docker** - Containers, images
- **helm** - Charts, releases
- **And many more!**

### How a command's completion is found

A bash completion script installed on the system, or an entry of the
registry below, is used as is. Otherwise Dirvana asks the command itself,
through the protocol it speaks: Cobra's `__complete` (kubectl, helm…),
urfave/cli v3's `--generate-shell-completion`, or the `COMP_LINE`
variable (terraform, vault…).

Asking means running the command, so Dirvana first reads its file and only
tries a protocol when the command is a compiled binary containing that
protocol's keyword. A script, or a binary such as `make` or `mkdir`, is
never run to complete its arguments. The tries run in an empty temporary
directory; once a protocol has answered, it is remembered for 24 hours and
completion runs in your current directory.

Tools installed by [aqua](https://aquaproj.github.io/) are all links to
`aqua-proxy`, and [mise](https://mise.jdx.dev/) shims are all links to
`mise`: Dirvana asks `aqua which` or `mise which` for the binary the
current directory uses, then reads and runs that one.

Other launchers that do not lead to the tool's own binary - snap, nix
wrapper scripts, asdf shims - get no automatic detection: their file holds
no protocol keyword, and running them blindly is what this rule avoids.

A wrapper script around a tool gets the tool's completion with the
`completion` field (see [Completion for Wrapper Commands](#completion-for-wrapper-commands)).

---

## Completion Registry

Some commands don't have built-in completion support. Dirvana provides a [completion registry](https://github.com/NikitaCOEUR/dirvana/tree/main/registry) with custom completions.

### Using Registry Completions

The registry is automatically used when you specify a `completion` field:

```yaml
aliases:
  gov: govc # Uses govc completion from registry
```

### Contributing to Registry

You can contribute custom completions to the registry. See the [registry README](https://github.com/NikitaCOEUR/dirvana/tree/main/registry) for details.

---

## Completion for Custom Commands

If your command doesn't have completion support and isn't in the registry, contribute !

Add a completion script to the Dirvana registry. See [registry/README.md](https://github.com/NikitaCOEUR/dirvana/tree/main/registry).

---

## Examples

### Kubernetes Aliases

```yaml
aliases:
  k:
    command: kubecolor
    completion: kubectl

  kubectl: kubectl

  kust: kustomize

  kns: kubens

  kctx: kubectx

  h:
    command: helm
    completion: helm
```

### Git Aliases

```yaml
aliases:
  g:
    command: git
    completion: git

  gco:
    command: git checkout
    completion: git

  gp:
    command: git push
    completion: git
```

### Docker Aliases

```yaml
aliases:
  d:
    command: docker
    completion: docker

  dc:
    command: docker compose
    completion: docker
```

---

## Troubleshooting

### Completion Not Working

1. **Check dirvana status:**
   ```bash
   dirvana status # Shows the hook and the detected completions
   ```

2. **Ensure dirvana is setup :**
   ```bash
   dirvana setup
   # Reload your shell or source ~/.bashrc / ~/.zshrc
   ```

3. **Is the directory authorized?**
   ```bash
   dirvana allow
   ```

4. **Test dirvana completion:**
   ```bash
   dirvana completion -- k get ""   # What k get <TAB> is offered
   ```

### Completion for Wrapper Commands

If you're wrapping a command, use the wrapped command for completion:

```yaml
aliases:
  # Wrapper around kubectl
  k:
    command: kubecolor  # Colorized kubectl
    completion: kubectl # Use kubectl completion
```

---

> [!NOTE]
> See the [completion registry](https://github.com/NikitaCOEUR/dirvana/tree/main/registry) for available custom completions.
