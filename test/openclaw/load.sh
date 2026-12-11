git config --global --add safe.directory '*'
cp -r /plugin /root/plugin && cd /root/plugin && npm install --silent 2>&1 | tail -3
agentenv init | tail -1
echo "## install plugin"; openclaw plugins install --link --force --accept-capabilities /root/plugin 2>&1 | tail -8
echo "## inspect"; openclaw plugins inspect agentenv --runtime 2>&1 | tail -40
echo "## allow the instruction hook and put the declared tools on the shell tool's path"
openclaw config set plugins.entries.agentenv.hooks.allowConversationAccess true 2>&1 | tail -2
openclaw config set tools.exec.pathPrepend '["/root/.agentenv/profile/bin"]' 2>&1 | tail -2
openclaw plugins inspect agentenv --runtime 2>&1 | grep -A6 -E "Typed hooks|Diagnostics"
