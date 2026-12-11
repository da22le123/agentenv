# Experiment image: the Debian + Nix + OpenClaw host, plus the plugin and one pinned package index.
# Build from code/agentenv:  docker build -f eval/Dockerfile -t agentenv-eval .
FROM agentenv-openclaw
# The base image ships ImageMagick; remove it so image tasks are not already solved on a fresh machine.
RUN apt-get purge -y -qq 'imagemagick*' 'libmagick*' >/dev/null 2>&1; apt-get autoremove -y -qq >/dev/null 2>&1; ! command -v identify && ! command -v convert
COPY openclaw-plugin /opt/plugin
RUN cd /opt/plugin && npm install --silent >/dev/null 2>&1 && ls node_modules | head -3
# One package index version for the whole experiment, fetched once so every host starts equal.
RUN REV=$(nix flake metadata --json github:NixOS/nixpkgs/nixpkgs-unstable | grep -o '"revision":"[0-9a-f]*"' | cut -d'"' -f4) \
 && echo "$REV" > /etc/agentenv-nixpkgs && nix flake prefetch "github:NixOS/nixpkgs/$REV" >/dev/null 2>&1 && cat /etc/agentenv-nixpkgs
# The command-lookup database (which package ships which command), also pinned and fetched once.
RUN DB=$(nix flake metadata --json github:nix-community/nix-index-database | grep -o '"revision":"[0-9a-f]*"' | cut -d'"' -f4) \
 && echo "github:nix-community/nix-index-database/$DB" > /etc/agentenv-indexdb \
 && nix build --no-link "$(cat /etc/agentenv-indexdb)#nix-index-with-db" >/dev/null 2>&1 && cat /etc/agentenv-indexdb
