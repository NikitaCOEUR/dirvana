<div align="center">

<img src="docs/static/DirvanaLogo.png" alt="dirvana: reach directory nirvana" width="420">

**Step into a project and its aliases, functions, variables and completions are there.
Step out, and your shell is as it was.**

[![Read the Docs](https://img.shields.io/badge/read-docs-informational)](https://nikitacoeur.github.io/dirvana/)
[![GitHub Release](https://img.shields.io/github/v/release/NikitaCOEUR/dirvana?sort=semver&display_name=release&style=flat&color=%2300ADD8)](https://github.com/NikitaCOEUR/dirvana/releases) [![codecov](https://codecov.io/gh/NikitaCOEUR/dirvana/graph/badge.svg?token=IBRJQQQB3V)](https://codecov.io/gh/NikitaCOEUR/dirvana) [![License](https://img.shields.io/github/license/NikitaCOEUR/dirvana)](LICENSE) ![GitHub repo size](https://img.shields.io/github/repo-size/NikitaCOEUR/dirvana)

[Try it in your browser](https://nikitacoeur.github.io/dirvana/docs/try/) ·
[Quick start](https://nikitacoeur.github.io/dirvana/docs/quick-start/) ·
[Recipes](https://nikitacoeur.github.io/dirvana/docs/recipes/) ·
[Documentation](https://nikitacoeur.github.io/dirvana/)

</div>

## One file

```yaml
# ~/shop/.dirvana.yml
aliases:
  up: docker compose up -d
  k:
    command: kubecolor
    completion: kubectl       # Tab completes as kubectl does

functions:
  logs: docker compose logs -f "${1:-web}"

env:
  KUBECONFIG: '{{ env "HOME" }}/.kube/{{ base .DIRVANA_DIR }}'
  PATH:
    prepend: [bin, node_modules/.bin]
```

```console
~ $ cd shop
~/shop $ k get po<TAB>
poddisruptionbudgets  pods  podtemplates
~/shop $ cd ..
~ $ k
bash: k: command not found
```

Commit it, and everyone who works on the project has the same short commands, in bash, zsh or fish.

## Four promises

- **Nothing remains.** On the way out, each variable gets back the value it had. From `PATH`, only the entries dirvana added are taken.
- **Tab still works.** Aliases complete as the command behind them, wrappers included.
- **Arriving runs nothing.** A `cd` works out values. Your commands run when you type them. The one exception, `env: {sh: ...}`, needs its own approval and is on its way out.
- **You are asked first.** A cloned project loads nothing until `dirvana allow`, which shows what it defines. When a pull changes it, you are told what moved.

Also: configs that [inherit and override](https://nikitacoeur.github.io/dirvana/docs/configuration/#how-files-merge) down the tree, [conditions and fallbacks](https://nikitacoeur.github.io/dirvana/docs/advanced/conditional-aliases/), [templates](https://nikitacoeur.github.io/dirvana/docs/advanced/templates/), and a JSON Schema for your editor.

## Install

```bash
curl -fsSL https://nikitacoeur.github.io/dirvana/install.sh | sh
dirvana setup      # adds one line to your shell's rc file: open a new terminal after it
```

The [script](docs/static/install.sh) puts the latest binary in `~/.local/bin`, for Linux and macOS, after checking it against the release's checksums. You can also [download it yourself, use aqua or `go install`](https://nikitacoeur.github.io/dirvana/docs/installation/).

Then, in a project:

```bash
dirvana init       # writes a first .dirvana.yml
dirvana allow      # shows what it defines, and trusts it
```

> [!NOTE]
> Dirvana is in beta. Something odd, or missing? [Tell us](https://github.com/NikitaCOEUR/dirvana/issues).

## Contribute

[Building, testing, sending a change](https://nikitacoeur.github.io/dirvana/docs/development/). Release notes are on the [releases page](https://github.com/NikitaCOEUR/dirvana/releases).

[MIT](LICENSE), by [Nikita C](https://github.com/NikitaCOEUR).
