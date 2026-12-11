# setup.sh <arm> [<declaration repo to rebuild from>]     arms: baseline | plugin | plugin-guard
ARM="$1"; FROM="$2"
git config --global --add safe.directory '*'
openclaw models auth paste-token --provider anthropic < /run/claude-token >/dev/null 2>&1 || { echo "SETUP_ERROR token"; exit 1; }
mkdir -p /work /state && cp -r /fixtures/. /work/
export AGENTENV_NIXPKGS="$(cat /etc/agentenv-nixpkgs)"
export AGENTENV_INDEX_DB="$(cat /etc/agentenv-indexdb)"
S=$(date +%s)
if [ "$ARM" != baseline ]; then
  if [ -n "$FROM" ]; then agentenv init --from "$FROM" >/dev/null 2>&1 || { echo "SETUP_ERROR rebuild"; exit 1; }
  else
    agentenv init >/dev/null 2>&1 || { echo "SETUP_ERROR init"; exit 1; }
    agentenv mode "${AGENTENV_MODE:-open}" >/dev/null   # the experiments so far let the agent act on its own
    git init -q --bare -b main /out/remote.git && git -C /root/.agentenv/decl remote add origin /out/remote.git && agentenv push >/dev/null
  fi
fi
echo "INIT_SECONDS=$(( $(date +%s) - S ))"
openclaw plugins install --link --force --accept-capabilities /opt/plugin >/dev/null 2>&1 || { echo "SETUP_ERROR plugin"; exit 1; }
if [ "$ARM" != baseline ]; then
  openclaw config set plugins.entries.agentenv.hooks.allowConversationAccess true >/dev/null 2>&1
  openclaw config set tools.alsoAllow '["software_add","software_remove","software_search","software_status","software_restore"]' >/dev/null 2>&1
  openclaw config set tools.exec.pathPrepend '["/root/.agentenv/profile/bin"]' >/dev/null 2>&1
fi
python3 /t/state.py snapshot
echo "SETUP_OK"
