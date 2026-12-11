# Host B: a fresh host, built from the declaration alone.
set -e
git config --global --add safe.directory '*'
export PATH=/tool:$HOME/.agentenv/profile/bin:$PATH
echo "## rebuild from latest version";  agentenv init --from /shared/remote.git
command -v pdftotext; command -v rg; command -v jq || echo "jq: absent (correct, it was undone)"
pdftotext -v 2>&1 | head -1; rg --version | head -1
echo "## rebuild from an OLDER version (before the undo)"
export AGENTENV_HOME=/root/old; export PATH=/root/old/profile/bin:$PATH
agentenv init --from /shared/remote.git --rev "$(cat /shared/rev_with_jq)"
/root/old/profile/bin/jq --version
