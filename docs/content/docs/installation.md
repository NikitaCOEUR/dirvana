---
title: "Installation"
description: "Install dirvana and hook it to bash, zsh or fish."
weight: 10
---

# Installation

One binary, and one line in your shell's rc file.

You need bash, zsh or fish on Linux, macOS or WSL. The bash that macOS ships, 3.2, loads your environment too, but completion is only tested with bash 4 and later.

## Get the binary

{{< tabs "install" >}}
{{< tab "Script" >}}
```bash
curl -fsSL https://nikitacoeur.github.io/dirvana/install.sh | sh
```

It puts the latest version in `~/.local/bin`, after checking it against the checksums of the release. Run it again to update. [Read it first](https://nikitacoeur.github.io/dirvana/install.sh) if you like: it is short.

To choose the version or the directory:

```bash
curl -fsSL https://nikitacoeur.github.io/dirvana/install.sh | DIRVANA_VERSION=0.14.0 DIRVANA_BIN_DIR=~/bin sh
```
{{< /tab >}}
{{< tab "Download" >}}
Pick your platform: `Linux` or `Darwin` (macOS), then `x86_64` or `arm64` (Apple Silicon). The latest version is on the [releases page](https://github.com/NikitaCOEUR/dirvana/releases).

```bash
VERSION=0.14.0
PLATFORM=Linux_x86_64
curl -fsSL "https://github.com/NikitaCOEUR/dirvana/releases/download/v${VERSION}/dirvana_${VERSION}_${PLATFORM}.tar.gz" |
  sudo tar -xz -C /usr/local/bin dirvana
```
{{< /tab >}}
{{< tab "Go" >}}
For those who have Go already, 1.21 or later, which fetches a newer toolchain by itself when dirvana needs it.

```bash
go install github.com/NikitaCOEUR/dirvana/cmd/dirvana@latest
```

The binary goes to `$(go env GOPATH)/bin`, which must be in your `PATH`.
{{< /tab >}}
{{< tab "aqua" >}}
In your [aqua](https://aquaproj.github.io/) config, with the version you want:

```yaml
packages:
  - name: NikitaCOEUR/dirvana@v0.14.0
```

```bash
aqua install --link-only
```
{{< /tab >}}
{{< /tabs >}}

## Hook it to your shell

```bash
dirvana setup
```

It finds which shell you use, writes the hook to `~/.config/dirvana/` and adds one line to your rc file to load it. Name the shell to choose it yourself: `dirvana setup zsh`.

Then open a new terminal, or load the rc file again:

{{< tabs "reload" >}}
{{< tab "bash" >}}
```bash
source ~/.bashrc
```
{{< /tab >}}
{{< tab "zsh" >}}
```zsh
source ~/.zshrc
```
{{< /tab >}}
{{< tab "fish" >}}
```fish
source ~/.config/fish/config.fish
```
{{< /tab >}}
{{< /tabs >}}

Prefer to edit the rc file yourself? `dirvana hook --shell zsh` prints the hook.

## Check

```bash
dirvana status
```

It says which shell was found and whether the hook is in place. If something stands in the way, it tells you what to run.

## Update, or leave

After an update, `dirvana status` tells you if the hook changed. Run `dirvana setup` again if so.

To leave, `dirvana setup --uninstall` takes its line out of your rc file. Then delete the binary, along with `~/.config/dirvana`, `~/.cache/dirvana` and `~/.local/share/dirvana`.

Next: [your first project](../quick-start).
