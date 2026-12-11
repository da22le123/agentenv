# A Debian host (so apt-get exists, as on a typical server) with Nix, Node and OpenClaw.
FROM node:24-bookworm
RUN apt-get update -qq && apt-get install -y -qq xz-utils git curl ca-certificates >/dev/null \
 && mkdir -m 0755 /nix && mkdir -p /etc/nix \
 && printf 'build-users-group =\nsandbox = false\nfilter-syscalls = false\nexperimental-features = nix-command flakes\n' > /etc/nix/nix.conf \
 && curl -sL https://nixos.org/nix/install | sh -s -- --no-daemon >/dev/null 2>&1
ENV USER=root
ENV PATH=/tool:/root/.agentenv/profile/bin:/root/.nix-profile/bin:$PATH
RUN nix --version && node --version \
 && npm install -g openclaw@2026.11.2 --allow-scripts=openclaw 2>&1 | tail -2 && openclaw --version
