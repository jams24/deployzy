# Deployzy sandbox image: AI coding agents (Claude Code, Codex, opencode).
# Built ON the primary host (never pulled): see build.sh. Runs under gVisor.
FROM node:22-bookworm-slim

ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update && apt-get install -y --no-install-recommends \
      git curl ca-certificates openssh-client python3 python3-venv python3-pip \
      ripgrep fd-find jq less nano vim-tiny procps unzip zip build-essential tini \
    && ln -sf /usr/bin/fdfind /usr/local/bin/fd \
    && rm -rf /var/lib/apt/lists/*

RUN npm install -g --no-audit --no-fund @anthropic-ai/claude-code @openai/codex opencode-ai \
    && npm cache clean --force

# Claude Code: we're root inside an isolated gVisor sandbox.
ENV IS_SANDBOX=1 \
    DISABLE_AUTOUPDATER=1 \
    PIP_BREAK_SYSTEM_PACKAGES=1 \
    EDITOR=nano

# opencode: route saved Deployzy keys through the gateway (shim wins on PATH).
COPY dz-ai-env dz-opencode-config /usr/local/bin/
COPY opencode-shim /usr/local/sbin/opencode
COPY shim-claude /usr/local/sbin/claude
COPY shim-codex /usr/local/sbin/codex
RUN chmod 755 /usr/local/bin/dz-ai-env /usr/local/bin/dz-opencode-config /usr/local/sbin/opencode /usr/local/sbin/claude /usr/local/sbin/codex

COPY motd.sh /etc/profile.d/deployzy-motd.sh
# Interactive shells: refresh gateway routing (keys saved since start), then MOTD.
RUN printf '\n[ -n "$PS1" ] && eval "$(/usr/local/bin/dz-ai-env)"\n[ -n "$PS1" ] && [ -z "$DZ_MOTD_SHOWN" ] && . /etc/profile.d/deployzy-motd.sh\n' >> /etc/bash.bashrc

WORKDIR /workspace
