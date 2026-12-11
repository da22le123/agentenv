# Host A: a persistent host where developer and agent both make changes.
set -e
git config --global --add safe.directory '*'
mkdir -p /opt/bin
export PATH=/tool:$HOME/.agentenv/profile/bin:/opt/bin:$PATH
rm -rf /shared/remote.git; git init -q --bare -b main /shared/remote.git
echo "## init";            agentenv init
git -C ~/.agentenv/decl remote add origin /shared/remote.git
echo "## S1 developer add"; AGENTENV_WRITER=developer agentenv add poppler-utils
echo "## S3 agent add";     AGENTENV_WRITER=agent agentenv add jq
                            AGENTENV_WRITER=agent agentenv add ripgrep
echo "## usable now?";      pdftotext -v 2>&1 | head -1; jq --version; rg --version | head -1
echo "## bad name";         AGENTENV_WRITER=agent agentenv add nosuchpackage123 || true
echo "## bypass: something installed outside the tool"
printf '#!/bin/sh\necho rogue\n' > /opt/bin/rogue; chmod +x /opt/bin/rogue
agentenv status
git -C ~/.agentenv/decl rev-parse HEAD > /shared/rev_with_jq
echo "## undo ONE earlier change (the jq add), keep the later ripgrep add"
agentenv undo "$(git -C ~/.agentenv/decl log -1 --format=%h --grep 'add jq')"
hash -r; command -v jq || echo "jq: gone"; command -v rg; command -v pdftotext
echo "## S4 agent remove, then re-add"; AGENTENV_WRITER=agent agentenv remove ripgrep; AGENTENV_WRITER=agent agentenv add ripgrep
echo "## history"; agentenv history
agentenv push; agentenv status
