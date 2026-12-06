# Shell Integration Tests

This directory contains Docker-based integration tests that validate Dirvana works correctly in real shell environments.

## Overview

Each shell has its own:
- **Dockerfile** - Creates a minimal environment with the shell installed
- **Test script** - Validates hooks, aliases, functions, and environment variables

## Supported Shells

- **Bash 5.3** (`Dockerfile.bash` + `test-bash.sh`)
- **Zsh 5.9** (`Dockerfile.zsh` + `test-zsh.sh`)
- **Fish** (`Dockerfile.fish` + `test-fish.sh`)

## Running Tests

### Using Task (recommended)

```bash
# Run all integration tests
task test-integration

# Run specific shell test
task test-integration-bash
task test-integration-zsh
task test-integration-fish

# Run all tests (unit + integration)
task test-all
```

### Using the script directly

```bash
# All shells at once
./run-tests.sh
```

### Manual Docker commands

The Dockerfiles build dirvana themselves. go.mod sets the Go version; pass it
so the image does not fall back to the Dockerfile's default:

```bash
# From the repository root
docker build -t dirvana-test-bash \
  --build-arg GO_VERSION="$(awk '/^go /{print $2}' go.mod)" \
  -f tests/integration/shells/Dockerfile.bash .
docker run --rm dirvana-test-bash
```

## What Gets Tested

Each integration test validates:

1. **Aliases** - Tests that aliases defined in config are available
2. **Functions** - Tests that shell functions work correctly
3. **Static Environment Variables** - Validates static env vars are set
4. **Dynamic Environment Variables** - Tests shell command execution for env vars
5. **Hierarchy, config flags and authorization** - Child configs, `local_only`,
   `ignore_global`, unauthorized directories
6. **Installed hook** - `test-hook.sh` starts an interactive shell with the
   configuration `dirvana setup` wrote in the image, `cd`s into the project,
   runs an alias, then `cd`s out and checks it is gone

Tests 1 to 5 load dirvana with `eval "$(dirvana export)"` themselves, so only
the last one exercises the hook (`PROMPT_COMMAND`, `chpwd`,
`--on-variable PWD`). The hook does nothing unless stdin is a terminal, so
`test-hook.sh` runs the shell under `script` (util-linux), which gives it a
pseudo-terminal and types the commands into it.

## CI/CD Integration

These tests run automatically in GitHub Actions via `.github/workflows/integration.yml`:
- Runs on every push and pull request
- Tests all shells in parallel
- Provides detailed output on failures

## Adding New Shell Tests

To add a new shell (e.g., `ksh`):

1. Create `Dockerfile.ksh`:
   ```dockerfile
   FROM <base-image-with-ksh>
   # Copy binary, create config, install hook
   COPY bin/dirvana /usr/local/bin/dirvana
   RUN dirvana setup --shell ksh
   COPY tests/integration/shells/test-ksh.sh /test-ksh.sh
   CMD ["/test-ksh.sh"]
   ```

2. Create `test-ksh.sh`:
   ```bash
   #!/bin/ksh
   # Test aliases, functions, env vars
   ```

3. Update `run-tests.sh` to include the new shell

4. Update `.github/workflows/integration.yml` with a new job
