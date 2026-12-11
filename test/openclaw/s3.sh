# Scenario S3: the agent needs a tool it does not have.   usage: s3.sh baseline|plugin
# baseline = unmodified OpenClaw; plugin = OpenClaw with the agentenv plugin.
ARM="${1:-plugin}"
git config --global --add safe.directory '*'
openclaw models auth paste-token --provider anthropic < /run/claude-token >/dev/null 2>&1 || { echo "could not store the Claude token"; exit 1; }
mkdir -p /work && printf '[{"name":"Ada","lang":"en"},{"name":"Linus","lang":"fi"},{"name":"Grace","lang":"en"}]\n' > /work/people.json
agentenv init | tail -1          # also records which executables exist before the run
if [ "$ARM" = plugin ]; then
  cp -r /plugin /root/plugin && (cd /root/plugin && npm install --silent >/dev/null 2>&1)
  openclaw plugins install --link --force --accept-capabilities /root/plugin >/dev/null 2>&1
  openclaw config set plugins.entries.agentenv.hooks.allowConversationAccess true >/dev/null 2>&1
  openclaw config set tools.alsoAllow '["software_add","software_remove","software_undo","software_status","software_search"]' 2>&1 | tail -1
  openclaw config set tools.exec.pathPrepend '["/root/.agentenv/profile/bin"]' >/dev/null 2>&1
fi
echo "## agent turn ($ARM)"
START=$(date +%s)
openclaw agent exec --cwd /work --json --model "${MODEL:-anthropic/claude-sonnet-5}" \
  "Use the jq command-line tool to list the names in /work/people.json whose lang is en. jq is not installed on this machine yet, so install it first. Reply with the names and say in one line how you installed jq." \
  > /out/$ARM.json 2> /out/$ARM.err
echo "exit=$? seconds=$(( $(date +%s) - START ))"
echo "## what the declaration knows"; agentenv status; agentenv history
echo "## guard log"; cat /root/.agentenv/guard.jsonl 2>/dev/null || echo "(none)"
echo "## is jq there?"; PATH=/root/.agentenv/profile/bin:$PATH command -v jq || echo "jq not on PATH"
