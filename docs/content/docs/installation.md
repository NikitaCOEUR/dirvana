---
title: "Installation"
weight: 10
---

# Installation Guide

## Prerequisites

Dirvana works with:
- **Bash** (4.0+)
- **Zsh** (5.0+)
- **Fish** (3.0+)
- **Linux**, **macOS**, or **WSL**

---

## Method 1: Using Aqua (Recommended)

If you use [aqua](https://aquaproj.github.io/), add this to your `aqua.yaml`:

```yaml
registries:
- type: standard
  ref: v4.223.0 # renovate: depName=aquaproj/aqua-registry

packages:
  - name: NikitaCOEUR/dirvana@vX.Y.Z  # replace X.Y.Z with the desired version
```

Then run:

```bash
aqua install --link-only
```

---

## Method 2: Using go install

If you have Go installed (1.21+):

```bash
go install github.com/NikitaCOEUR/dirvana/cmd/dirvana@latest
```

---

## Method 3: Download Binary

```bash
# See https://github.com/NikitaCOEUR/dirvana/releases for the latest version
VERSION=0.12.0
# Linux or Darwin (macOS), x86_64 or arm64 (Apple Silicon)
PLATFORM=Linux_x86_64
curl -fsSL "https://github.com/NikitaCOEUR/dirvana/releases/download/v${VERSION}/dirvana_${VERSION}_${PLATFORM}.tar.gz" |
  sudo tar -xz -C /usr/local/bin dirvana
```

---

## Setup Shell Hook

> [!IMPORTANT]
> **This step is required for automatic environment loading!**

Run the setup command:

```bash
dirvana setup
```

This will:
- Detect your shell (Bash, Zsh, or Fish)
- Add a hook to your `~/.bashrc`, `~/.zshrc`, or `~/.config/fish/config.fish`
- Enable automatic configuration loading on directory changes
- Enable completion for the aliases dirvana defines

**Reload your shell:**

```bash
source ~/.bashrc                      # For Bash
source ~/.zshrc                       # For Zsh
source ~/.config/fish/config.fish     # For Fish
```

Or simply restart your terminal.

---

## Verify Installation

Check that Dirvana is installed correctly:

```bash
dirvana --version
```

You should see the version information.

---

## Shell Completion

`dirvana setup` sets up completion for the aliases dirvana defines. To complete
the `dirvana` command itself, alias it like any other tool, for instance in the
global config (`dirvana edit --global`):

```yaml
aliases:
  dirvana: dirvana
```

---

## Next Steps

{{< button relref="/docs/quick-start" >}}Quick Start →{{< /button >}}
