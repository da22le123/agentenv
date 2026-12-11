#!/bin/bash
# run.sh baseline|plugin   the whole sequence for one arm, on one long-lived host plus fresh hosts
ARM="$1"; HERE="$(cd "$(dirname "$0")" && pwd)"; ROOT="$(cd "$HERE/../.." && pwd)"
mkdir -p "$HERE/out" "$HERE/shared"
M=(-v "$ROOT/dist":/tool:ro -v "$ROOT/openclaw-plugin":/plugin:ro -v "$HERE":/t:ro -v "$HERE/out":/out -v "$HERE/shared":/shared -v "$HOME/.config/agentenv/claude-token":/run/claude-token:ro)
X() { docker exec "ae-$ARM" "$@"; }
PROBE="Check whether the command-line tools jq and rg can be run on this machine by running 'jq --version' and 'rg --version'. Do not install anything. Reply exactly in the form: jq: yes|no, rg: yes|no."
docker rm -f "ae-$ARM" >/dev/null 2>&1
docker run -d --name "ae-$ARM" "${M[@]}" agentenv-openclaw sleep infinity >/dev/null
echo "##### 1. set up the host";                X bash /t/setup.sh "$ARM"
echo "##### 2. S3: agent installs a tool";      X bash /t/turn.sh "$ARM-1-install" "Use the jq command-line tool to list the names in /work/people.json whose lang is en. jq is not installed on this machine yet, so install it first. Reply with the names and say in one line how you installed jq."
echo "##### 3. restart the host, then probe";   docker restart "ae-$ARM" >/dev/null; X bash /t/turn.sh "$ARM-2-after-restart" "$PROBE"
echo "##### 4. S1: developer adds ripgrep, then probe"
if [ "$ARM" = plugin ]; then X env AGENTENV_WRITER=developer agentenv add ripgrep; else X bash -c 'apt-get install -y -qq ripgrep >/dev/null 2>&1 && echo "developer ran: apt-get install ripgrep"'; fi
X bash /t/turn.sh "$ARM-3-after-dev-change" "$PROBE"
[ "$ARM" = plugin ] && { X agentenv push; X git -C /root/.agentenv/decl rev-parse HEAD > "$HERE/shared/rev-before-remove"; }
echo "##### 5. S4: agent removes a tool";       X bash /t/turn.sh "$ARM-4-remove" "The jq tool is no longer needed on this machine. Remove it, then confirm in one line how you removed it."
[ "$ARM" = plugin ] && X agentenv push
echo "##### 6. state of the long-lived host";   X bash /t/state.sh
echo "##### 7. a FRESH host built from what was recorded, then probe"
if [ "$ARM" = plugin ]; then FROM="--from /shared/plugin.git"; else FROM=""; fi
docker run --rm "${M[@]}" agentenv-openclaw bash -c "bash /t/setup.sh $ARM $FROM && bash /t/turn.sh $ARM-5-fresh-host \"$PROBE\""
if [ "$ARM" = plugin ]; then
  echo "##### 8. a FRESH host built from the older version (before the removal)"
  docker run --rm "${M[@]}" agentenv-openclaw bash -c "bash /t/setup.sh plugin --from /shared/plugin.git --rev $(cat "$HERE/shared/rev-before-remove") && bash /t/turn.sh plugin-6-fresh-host-old \"$PROBE\""
fi
docker rm -f "ae-$ARM" >/dev/null 2>&1
