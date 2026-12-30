---
title: "Contributing"
description: "Build dirvana, test it, and send a change."
weight: 50
---

# Contributing

Build it, test it, and send a change.


## Prerequisites

- **Go**, at the version in `go.mod` or later
- **Task** - Build automation ([install](https://taskfile.dev/))
- **aqua** (optional) - Dependency management ([install](https://aquaproj.github.io/))


## Building

```bash
# Build binary
task build

# Build with dev features (tracing support)
task build-dev
```

Binary will be in `bin/dirvana`. Multi-platform release builds are
handled by GoReleaser (`goreleaser release --snapshot --clean` for a
local dry run).


## Testing

```bash
# List everything
task --list

# Run unit tests
task test

# Run tests with coverage
task test-coverage

# Run tests with verbose output
task test-verbose

# Look for bugs with random configs and sessions, in the shells you have
task fuzz TIME=60s

# Run integration tests (Docker required)
task test-integration

# Run specific shell integration test
task test-integration-bash
task test-integration-zsh
task test-integration-fish

# Run all tests (unit + integration)
task test-all
```


## Integration tests

They run dirvana in a real bash, zsh and fish, each in a Docker image: setup, hook, aliases, functions, variables, and leaving a directory.

A separate expect-based completion suite (`task test-completion`) exercises
interactive TAB completion in Docker for bash, zsh and fish; it runs weekly
in CI, and on demand from the Actions tab.


## Project structure

```
dirvana/
├── cmd/
│   └── dirvana/          # CLI entry point
├── internal/
│   ├── auth/             # Authorization system
│   ├── cache/            # Cache management
│   ├── cli/              # CLI commands
│   ├── completion/       # Auto-completion engines
│   ├── config/           # Configuration loading
│   ├── condition/        # when: conditions of aliases
│   ├── core/             # Active configs and merged context
│   ├── fsutil/           # State files and paths
│   ├── logger/           # Logging
│   ├── setup/            # Shell hook installation
│   ├── shell/            # Shell code generation and templates
│   ├── status/           # Status report
│   ├── timing/           # Performance timing
│   ├── trace/            # Execution tracing (dev builds)
│   └── tui/              # Terminal output
├── pkg/
│   └── version/          # Version information
├── registry/             # Completion scripts registry
├── schema/               # JSON Schema
├── examples/             # Example configurations
├── tests/                # Integration tests
└── Taskfile.yml          # Build automation
```



## Code quality

```bash
# Format code
task fmt

# Run linter
task lint

# Coverage: CI compares it with the main branch
task test-coverage
```


## Release process

This project uses [GoReleaser](https://goreleaser.com/) for automated releases with semantic versioning.

### Conventional Commits

All commits must follow [Conventional Commits](https://www.conventionalcommits.org/):

- `feat:` - New features (minor version bump)
- `fix:` - Bug fixes (patch version bump)
- `perf:` - Performance improvements (patch version bump)
- `refactor:` - Code refactoring (patch version bump)
- `docs:` - Documentation changes (no version bump)
- `test:` - Test changes (no version bump)
- `chore:` - Maintenance tasks (no version bump)

**Breaking changes**: Add `BREAKING CHANGE:` in commit footer or `!` after type.

### Creating a Release

1. Ensure all commits follow conventional commit format
2. Create and push a tag:
   ```bash
   git tag -a v1.0.0 -m "Release v1.0.0"
   git push origin v1.0.0
   ```
3. GitHub Actions automatically:
   - Runs tests
   - Builds binaries for all platforms
   - Creates GitHub release with changelog


## Documentation

The site is in `docs/`, built with Hugo: see [its README](https://github.com/NikitaCOEUR/dirvana/tree/main/docs). A test validates every config shown in it, so an example that stops working fails the build.

The reasons behind the design are in [`docs/design/`](https://github.com/NikitaCOEUR/dirvana/tree/main/docs/design).

## Before a pull request

Please make sure that:

- All commits follow [Conventional Commits](https://www.conventionalcommits.org/)
- All tests pass: `task test`
- Code is formatted: `task fmt`
- Linter passes: `task lint`
- New code comes with tests


## Pull request process

1. Fork the repository
2. Create a feature branch: `git checkout -b feat/my-feature`
3. Make your changes
4. Run tests: `task test-all`
5. Commit with conventional commits
6. Push and create a pull request


## Getting help

- [GitHub Issues](https://github.com/NikitaCOEUR/dirvana/issues) - Bug reports and feature requests
- [GitHub Discussions](https://github.com/NikitaCOEUR/dirvana/discussions) - Questions and discussions


## License

MIT License - See [LICENSE](https://github.com/NikitaCOEUR/dirvana/blob/main/LICENSE) for details.
