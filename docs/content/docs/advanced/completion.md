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

1. a bash completion script installed on the system, or one from dirvana's [registry](https://github.com/NikitaCOEUR/dirvana/tree/main/registry);
2. the command itself, through the protocol it speaks: Cobra (`kubectl`, `helm`), urfave/cli v3, or `COMP_LINE` (`terraform`, `vault`).

Asking a command means running it, so dirvana reads its file first. It only asks a compiled program that contains the marks of a protocol. A script, or a program such as `make`, is never run to complete its arguments.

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
