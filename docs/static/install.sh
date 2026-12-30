#!/bin/sh
# Installs dirvana, or updates it:
#   curl -fsSL https://nikitacoeur.github.io/dirvana/install.sh | sh
#
# DIRVANA_VERSION=0.13.0  installs that version rather than the latest
# DIRVANA_BIN_DIR=/a/dir  installs there rather than in ~/.local/bin
set -eu

releases=https://github.com/NikitaCOEUR/dirvana/releases

die() {
  echo "dirvana: $*" >&2
  exit 1
}

get() {
  curl -fsSL --proto '=https' --retry 2 -o "$2" "$1" || die "could not download $1"
}

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1"
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1"
  else
    die "sha256sum or shasum is needed to check the download"
  fi | cut -d ' ' -f 1
}

# In a function, so that a download cut short runs nothing
main() {
  command -v curl >/dev/null 2>&1 || die "curl is needed"

  os=$(uname -s)
  case $os in
    Linux | Darwin) ;;
    *) die "no binary for $os: Linux, macOS and WSL only" ;;
  esac
  arch=$(uname -m)
  case $arch in
    x86_64 | amd64) arch=x86_64 ;;
    arm64 | aarch64) arch=arm64 ;;
    *) die "no binary for $arch: with Go, see $releases" ;;
  esac

  version=${DIRVANA_VERSION:-}
  if [ -z "$version" ]; then
    # Redirects to .../releases/tag/v<latest>
    latest=$(curl -fsSLI --proto '=https' --retry 2 -o /dev/null -w '%{url_effective}' "$releases/latest") ||
      die "could not find the latest version"
    version=${latest##*/}
  fi
  version=${version#v}
  case $version in
    [0-9]*.[0-9]*) ;;
    *) die "not a version: $version" ;;
  esac

  dir=${DIRVANA_BIN_DIR:-$HOME/.local/bin}
  mkdir -p "$dir" || die "cannot create $dir"
  # Beside its destination: replacing a dirvana in use must be a rename
  tmp=$(mktemp -d "$dir/.dirvana-install.XXXXXX") || die "cannot write to $dir"
  trap 'rm -rf "$tmp"' EXIT
  trap 'exit 1' HUP INT TERM

  archive=dirvana_${version}_${os}_${arch}.tar.gz
  echo "Downloading dirvana $version for $os $arch"
  get "$releases/download/v$version/$archive" "$tmp/$archive"
  get "$releases/download/v$version/checksums.txt" "$tmp/checksums.txt"

  expected=$(awk -v file="$archive" '$2 == file { print $1 }' "$tmp/checksums.txt")
  actual=$(sha256 "$tmp/$archive")
  if [ -z "$expected" ] || [ "$actual" != "$expected" ]; then
    die "the checksum of $archive is wrong: nothing was installed"
  fi

  tar -xzf "$tmp/$archive" -C "$tmp" dirvana
  "$tmp/dirvana" --version >/dev/null || die "the binary does not run here: nothing was installed"
  mv -f "$tmp/dirvana" "$dir/dirvana"
  echo "Installed $dir/dirvana"

  command=dirvana
  case ":$PATH:" in
    *":$dir:"*)
      found=$(command -v dirvana || true)
      if [ "$found" != "$dir/dirvana" ]; then
        echo "Another one comes first in your PATH: $found"
        command=$dir/dirvana
      fi
      ;;
    *)
      echo "$dir is not in your PATH: add it to type dirvana"
      command=$dir/dirvana
      ;;
  esac
  echo "Then, once for each shell you use: $command setup"
}

main
