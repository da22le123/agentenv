# Software from outside the Nix package index: a binary at a URL, an archive at a URL, git repos.
set +e
git config --global --add safe.directory '*'
export PATH=/tool:$HOME/.agentenv/profile/bin:$PATH
export AGENTENV_WRITER=agent
agentenv init
echo "## single binary from a URL";  agentenv add yq --url https://github.com/mikefarah/yq/releases/download/v4.44.3/yq_linux_arm64
hash -r; yq --version
echo "## archive from a URL";        agentenv add fzf --url https://github.com/junegunn/fzf/releases/download/v0.55.0/fzf-0.55.0-linux_arm64.tar.gz
hash -r; fzf --version
echo "## git repo with plain scripts"; agentenv add neofetch --git github:dylanaraps/neofetch
hash -r; command -v neofetch; neofetch --version 2>&1 | head -1
echo "## git repo with its own Nix file"; agentenv add agenix --git github:ryantm/agenix
hash -r; command -v agenix
echo "## bad url"; agentenv add nope --url https://github.com/mikefarah/yq/releases/download/v4.44.3/does_not_exist
echo "## replace yq with a newer release"; agentenv add yq --url https://github.com/mikefarah/yq/releases/download/v4.45.1/yq_linux_arm64
hash -r; yq --version
echo "## undo the replace"; agentenv undo; hash -r; yq --version
agentenv status; agentenv history
echo "## entry files"; cat ~/.agentenv/decl/software/*.json
