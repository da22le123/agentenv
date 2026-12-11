# setup.sh baseline|plugin [--from <repo>] [--rev <version>]   prepare one host
ARM="$1"; shift
git config --global --add safe.directory '*'
openclaw models auth paste-token --provider anthropic < /run/claude-token >/dev/null 2>&1 || { echo "could not store the Claude token"; exit 1; }
mkdir -p /work && printf '[{"name":"Ada","lang":"en"},{"name":"Linus","lang":"fi"},{"name":"Grace","lang":"en"}]\n' > /work/people.json
if [ "$1" = "--from" ]; then agentenv init "$@" | head -1
else
  agentenv init | head -1
  rm -rf /shared/$ARM.git; git init -q --bare -b main /shared/$ARM.git
  git -C /root/.agentenv/decl remote add origin /shared/$ARM.git; agentenv push
fi
if [ "$ARM" = plugin ]; then
  cp -r /plugin /root/plugin && (cd /root/plugin && npm install --silent >/dev/null 2>&1)
  openclaw plugins install --link --force --accept-capabilities /root/plugin >/dev/null 2>&1
  openclaw config set plugins.entries.agentenv.hooks.allowConversationAccess true >/dev/null 2>&1
  openclaw config set tools.alsoAllow '["software_add","software_remove","software_undo","software_status","software_search"]' >/dev/null 2>&1
  openclaw config set tools.exec.pathPrepend '["/root/.agentenv/profile/bin"]' >/dev/null 2>&1
fi
echo "host ready ($ARM)"
