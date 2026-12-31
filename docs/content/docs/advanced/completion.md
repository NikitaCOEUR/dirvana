---
title: "Completion"
description: "How Tab keeps working on aliases, and what to do when it does not."
weight: 43
---

# Completion

An alias completes as the command behind it does. There is usually nothing to write.

```yaml
aliases:
  k: kubectl
  gco: git checkout
```

`k get po` completes pods, and `gco` completes branches, in bash, zsh and fish.

Variables, `sudo` and pipes in front do not get in the way: `KUBECONFIG=~/.kube/prod kubectl` completes with the pods of that cluster, and `cd app && npm run` with the scripts npm finds where you are. Only a command with a `$(…)`, a redirection or a subshell needs a `completion` of its own.

When you leave the project, a command that had the name of an alias gets its own completion back.

## When the command is a wrapper

Name the command whose completion you want:

```yaml
aliases:
  k:
    command: kubecolor
    completion: kubectl
  tf:
    command: task terraform --
    completion: terraform
```

`completion: false` turns it off.

## A tool that never had completion

Alias it to itself, and dirvana asks it:

```yaml
aliases:
  helm: helm
```

In your global config (`dirvana edit --global`), that works in every project. It is also how to complete `dirvana` itself.

## Where suggestions come from

In zsh and fish, the completion your shell already has for the command comes first. Otherwise, and always in bash, dirvana finds them, in this order:

1. the command itself, through the protocol it speaks: Cobra (`kubectl`, `helm`, `docker`), urfave/cli, or `COMP_LINE` (`terraform`, `vault`);
2. a bash completion script installed on the system or in your home;
3. the script the command prints, for those known to have one: `aws`, `black`, `bun`, `gcloud`, `gsutil`, `just`, `node`, `npm`, `pip`, `poetry`, `rg`, `rustup`, `task`, `uv`, `uvx`;
4. dirvana's [registry](https://github.com/NikitaCOEUR/dirvana/tree/main/registry) of scripts.

Asking a command means running it, so dirvana reads its file first. It only asks a compiled program that contains the marks of a protocol. A script of a project is never asked. The commands of the third line are asked once for theirs.

Completion scripts run with your own `PATH`, and without the variables of the project that can run code, such as `NODE_OPTIONS`. They do what they would without dirvana, though: that of `make` has `make` read the `Makefile`, `$(shell …)` included.

The first tries happen in an empty temporary directory. Once a protocol has answered, it is remembered for 24 hours, for that very file: another program of the same name is looked at afresh.

### Version managers

[aqua](https://aquaproj.github.io/) and [mise](https://mise.jdx.dev/) put links in front of the tools. Dirvana asks them which program the current directory uses, then asks that one.

Other launchers, such as snap, Nix wrapper scripts and asdf shims, do not lead to the tool's file. Dirvana cannot ask those.

## When Tab does nothing

```bash
dirvana completion -- k get ""
```

This prints what `k get` followed by <kbd>Tab</kbd> would offer. No output means that no source knows the command. Three ways out:

- install its bash completion script;
- point `completion` at a command that has one;
- [add it to the registry](https://github.com/NikitaCOEUR/dirvana/tree/main/registry), for everyone.
