---
title: "Troubleshooting"
description: "An alias is missing, a variable stayed, Tab does nothing: where to look."
weight: 45
---

# Troubleshooting

Start with `dirvana status`. It shows the hook, the files that apply, whether they are allowed, and everything they define.

## Nothing loads

- **The hook is not there.** `dirvana status` says so. Run `dirvana setup`, then open a new terminal.
- **bash on macOS** starts as a login shell, which reads `~/.bash_profile` and not `~/.bashrc`, where the hook is. Add `source ~/.bashrc` to it.
- **The project is not allowed.** Run `dirvana allow` in the directory that holds the file. Allowing a directory below it changes nothing; `dirvana status` gives the command to run.
- **You have not moved.** The hook works when the directory changes. After an edit, `cd .. && cd -`, or `eval "$(dirvana export)"`.
- **The file has an error.** Run `dirvana validate`.
- **You are outside a project.** Your global config only adds to projects.

## One alias is missing

- It is a name [your shell keeps for itself](../configuration#names-your-shell-keeps), such as `test` in fish.
- `dirvana validate` reports names that no shell accepts.

## "condition not met for alias"

The alias has a `when` that does not hold, and no `else`. The message lists what is missing.

## My function does not change directory

It runs in a process of its own. Put it in your rc file: see [Functions](../configuration#functions).

## My function cannot find another one

It sees the functions and aliases of the config, not those of your rc file. Move the other one to the config, or to your global config.

## Something stayed after I left

- **A virtualenv entry in `PATH`**: you activated it by hand inside the project, and dirvana leaves alone what it did not add. Run `deactivate`, ideally before leaving. Better, [let dirvana do it](../recipes#python-without-activate).
- **A variable your rc file or another tool set** is not dirvana's to remove.

## A variable is out of date

A template that reads another variable, with `{{ env "NAME" }}`, is worked out again on a `cd`. Without moving, run `eval "$(dirvana export)"`.

## Tab does nothing

Ask dirvana directly what it would suggest:

```bash
dirvana completion -- k get ""
```

If that prints suggestions, the shell is the place to look: run `dirvana setup` and open a new terminal. If it prints nothing, see [where suggestions come from](../advanced/completion#where-suggestions-come-from).

## dirvana is not found, in the hook

The hook calls dirvana by its full path. If you moved the binary, run `dirvana setup` again.

## Still stuck

`dirvana --log-level debug export` shows its reasoning. [Open an issue](https://github.com/NikitaCOEUR/dirvana/issues) with it and the output of `dirvana status --plain`. Both hold values from your config: remove the secrets first.
