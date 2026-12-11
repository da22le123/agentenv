# Updates: S2 (developer updates a package) and S8 (developer updates a package the agent installed).
set -e
git config --global --add safe.directory '*'
export PATH=/tool:$HOME/.agentenv/profile/bin:$PATH
v() { hash -r; echo "   jq: $(jq --version)   ripgrep: $(rg --version | head -1)"; }
echo "## init on an OLDER package index (nixos-25.11)"; AGENTENV_NIXPKGS=nixos-25.11 agentenv init
echo "## agent adds two tools";  AGENTENV_WRITER=agent agentenv add jq ripgrep; v
echo "## S8 developer updates ONLY jq"; AGENTENV_WRITER=developer agentenv update jq --from nixpkgs-unstable; v
agentenv status
echo "## undo that update"; agentenv undo; v
echo "## update everything (stays on the 25.11 branch)"; AGENTENV_WRITER=developer agentenv update --all; v
echo "## history"; agentenv history
