# Passed by CI from go.mod, the single source of the Go version; the default
# only serves a plain docker build and must follow go.mod
ARG GO_VERSION=1.27.4
FROM golang:${GO_VERSION}-alpine AS builder

# Install build dependencies
RUN apk add --no-cache git

# Set working directory
WORKDIR /build

# Copy go mod files first (better layer caching)
COPY go.mod go.sum ./
RUN go mod download

# Copy only necessary source files
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY pkg/ ./pkg/

# Build static binary
RUN CGO_ENABLED=0 go build -o dirvana ./cmd/dirvana

# Final stage
FROM debian:trixie-slim

# Install zsh and required tools (script, for an interactive session, comes
# with the essential bsdutils package)
RUN apt-get update && \
    apt-get install -y --no-install-recommends zsh git && \
    rm -rf /var/lib/apt/lists/*

# Copy the dirvana binary from builder
COPY --from=builder /build/dirvana /usr/local/bin/dirvana
RUN chmod +x /usr/local/bin/dirvana

# Create test directory and copy config
RUN mkdir -p /test/project
COPY tests/integration/shells/test-config-zsh.yml /test/project/.dirvana.yml

# Authorize the directory and auto-approve shell commands
RUN /usr/local/bin/dirvana allow --auto-approve-shell /test/project

# Install the hook
RUN /usr/local/bin/dirvana setup --shell zsh

# Copy test script
COPY tests/integration/shells/test-zsh.sh /test-zsh.sh
COPY tests/integration/shells/test-hook.sh /test-hook.sh
RUN chmod +x /test-zsh.sh /test-hook.sh

WORKDIR /test/project

CMD ["/test-zsh.sh"]
