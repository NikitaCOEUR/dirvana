---
title: "Security"
description: "What dirvana allow protects you from, what it cannot, and how to read what it shows."
weight: 38
---

# Security

What `dirvana allow` protects you from, and what it cannot.

## Before you allow

A project you just cloned loads nothing. Dirvana tells you there is a config and stops there. To let it in, you run `dirvana allow`, which shows what it defines:

```console
$ dirvana allow
Authorized: /home/you/shop
  aliases    ls, up
  variables  PATH
  ⚠️  ls will run: ls --color=auto
  ⚠️  PATH gets in front: /home/you/shop/bin
```

Read the lines marked ⚠️. They are the ones that act without you calling them by a name you know came from the project:

- an alias or function that **takes the place of a command**, such as `ls` or `git`;
- a variable that **can run code**, such as `PATH`, `BASH_ENV` or `LD_PRELOAD`;
- a variable that has a tool **read a file of the project** in which it finds programs to run, such as `KUBECONFIG` or `STARSHIP_CONFIG`.

These can act before you type any command of the project: your prompt and <kbd>Tab</kbd> run programs too. With `PATH`, a prompt that shows the git branch runs the `git` of the project if it has one. With `KUBECONFIG`, completing pods runs the credential helper the file names.

> [!CAUTION]
> Allowing a project is trusting it, as much as running its `Makefile` or its `npm install`. An alias named `ls` runs what its author chose. No check can tell a good one from a bad one: look before you allow.

## After you allow

The permission is for this directory's config, whatever it becomes. That config also applies in the directories below, but a config found in one of them needs its own `dirvana allow`.

When the config changes, by a `git pull` for instance, dirvana loads it and tells you once:

```console
dirvana: /home/you/shop/.dirvana.yml changed since you last saw it:
  ~ aliases/ls  ⚠️  takes the place of a command
  ~ aliases/up
  Not expected? Run: dirvana revoke /home/you/shop
```

It does not wait for an answer: the change is already in place when you read this. For a project whose changes you must review first, read the diff before you pull.

`dirvana list` shows what you have allowed, and `dirvana revoke` takes it back.

## What a cd can do

Loading a config works out values and runs none of its commands, with one exception: [`env: {sh: …}`](../configuration#sh-on-its-way-out). Those commands are shown to you and need a second approval, asked again when they change.

Templates cannot reach the network, and reading a file is limited to two seconds.

## Details that matter

- **Symlinks.** The permission goes to the real directory. Point the link elsewhere, and the new target needs its own.
- **Subdirectories.** Allowing `~/code` does not allow the projects you clone into it, nor does allowing a project allow a config a `git pull` adds deeper inside.
- **Shared machines.** `dirvana allow` warns when another user could change the file.
- **Names the shell uses.** What the shell calls or sets by itself is left out, and `dirvana allow` says so: functions such as `chpwd` or `precmd` and names starting with `_`, variables such as `UID`, `PS1`, `PROMPT_COMMAND` or `TMOUT`. A few variables, such as `RANDOM`, only take plain numbers.
- **Dirvana's own files.** A project that sets `HOME` or `XDG_DATA_HOME` does not move the list of what you allowed.
- **The global config** is yours and needs no permission.
- **Completion.** To complete a command, dirvana may run it, but only a compiled program that contains the marks of a completion protocol, or your own copy of a well-known tool such as `npm`. A script of the project is never run for that. Completion scripts that dirvana runs, as it does in bash, have your own `PATH`; some have the tool read the project, as that of `make` does. In zsh and fish, the completion of your shell comes first, and uses the `PATH` of the project like everything else you run there. [How completion is found](../advanced/completion#where-suggestions-come-from).

## Turning it off

`export DIRVANA_ENABLED=false` in a shell stops dirvana there. A config cannot set it.

Found a hole? [Open an issue](https://github.com/NikitaCOEUR/dirvana/issues) that says so without the details, and we will find a private way to talk.
