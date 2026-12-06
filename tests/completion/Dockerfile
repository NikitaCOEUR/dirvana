FROM debian:trixie-slim

# =====================
# Build variables
# =====================
ARG GO_VERSION=1.27.4
ARG KUBECTL_VERSION=stable
ARG TERRAFORM_VERSION=1.17.3
ARG AQUA_VERSION=2.66.1

# =====================
# System dependencies
# =====================
RUN apt-get update && apt-get install -y \
    bash \
    bash-completion \
    zsh \
    zsh-common \
    fish \
    expect \
    curl \
    wget \
    unzip \
    gnupg \
    ca-certificates \
    git \
    && rm -rf /var/lib/apt/lists/*

# =====================
# Go
# =====================
RUN curl -fsSL https://go.dev/dl/go${GO_VERSION}.linux-amd64.tar.gz | tar -C /usr/local -xzf -
ENV PATH="/usr/local/go/bin:${PATH}"

# =====================
# kubectl
# =====================
RUN if [ "$KUBECTL_VERSION" = "stable" ]; then \
      KUBECTL_VERSION=$(curl -L -s https://dl.k8s.io/release/stable.txt); \
    fi \
    && curl -fsSLo /usr/local/bin/kubectl \
      https://dl.k8s.io/release/${KUBECTL_VERSION}/bin/linux/amd64/kubectl \
    && chmod +x /usr/local/bin/kubectl

# =====================
# terraform
# =====================
RUN curl -fsSLo terraform.zip \
      https://releases.hashicorp.com/terraform/${TERRAFORM_VERSION}/terraform_${TERRAFORM_VERSION}_linux_amd64.zip \
    && unzip terraform.zip \
    && mv terraform /usr/local/bin/ \
    && rm terraform.zip

# =====================
# aqua
# =====================
RUN curl -fsSL \
      https://github.com/aquaproj/aqua/releases/download/v${AQUA_VERSION}/aqua_linux_amd64.tar.gz \
    | tar -xz -C /usr/local/bin \
    && chmod +x /usr/local/bin/aqua

# =====================
# A tool no shell ships completions for
# =====================
# Fish bundles completions for a thousand commands, so every real tool
# installed above is one fish can complete on its own. This one exists to
# cover the opposite case - the tool dirvana is actually there for - and
# it speaks the Cobra __complete protocol, nothing else. It is compiled:
# dirvana only probes native binaries, never scripts.
RUN mkdir /tmp/unpackaged-tool && printf '%s\n' \
    'package main' \
    'import ("fmt"; "os")' \
    '// A variable, as in Cobra: a comparison with a constant would be' \
    '// compiled to immediates and leave no keyword in the binary' \
    'var completeCmd = "__complete"' \
    'func main() {' \
    '    if len(os.Args) < 2 || os.Args[1] != completeCmd {' \
    '        fmt.Println("Usage: unpackaged-tool [command]")' \
    '        return' \
    '    }' \
    '    if len(os.Args) <= 3 {' \
    '        fmt.Print("alpha\tThe alpha command\nbeta\tThe beta command\n")' \
    '    } else {' \
    '        fmt.Print("nested-one\tA nested value\nnested-two\tAnother nested value\n")' \
    '    }' \
    '    fmt.Print(":4\n")' \
    '}' \
    > /tmp/unpackaged-tool/main.go \
    && go build -o /usr/local/bin/unpackaged-tool /tmp/unpackaged-tool/main.go \
    && rm -rf /tmp/unpackaged-tool /root/.cache/go-build

# =====================
# Installation of native completions
# =====================
# kubectl completion pour bash et zsh
RUN kubectl completion bash > /etc/bash_completion.d/kubectl && \
    mkdir -p /usr/share/zsh/site-functions && \
    kubectl completion zsh > /usr/share/zsh/site-functions/_kubectl

# terraform completion
RUN terraform -install-autocomplete || true

# aqua completion pour bash et zsh
RUN aqua completion bash > /etc/bash_completion.d/aqua && \
    aqua completion zsh > /usr/share/zsh/site-functions/_aqua

# Configuration des shells pour charger les completions
RUN echo 'source /etc/bash_completion' >> /root/.bashrc && \
    echo 'fpath=(/usr/share/zsh/site-functions $fpath)' >> /root/.zshrc && \
    echo 'autoload -Uz compinit' >> /root/.zshrc && \
    echo 'compinit -i' >> /root/.zshrc

# =====================
# Configuration des tests
# =====================
ENV TEST_SHELL=bash
ENV ZDOTDIR=/root
WORKDIR /app

# Le code et le binaire seront montés via volume
# On crée un lien symbolique vers le binaire compilé
RUN ln -s /app/bin/dirvana /usr/local/bin/dirvana

CMD ["sh", "-c", "cd tests/completion && go test -v ./..."]
