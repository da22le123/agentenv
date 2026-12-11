#!/bin/bash
# Scripted end-to-end tests of the tool in containers with real Nix. No model is involved.
# usage: tests/run.sh [directory holding the agentenv program]     default: dist (make build); legacy = the bash version
HERE="$(cd "$(dirname "$0")" && pwd)"; ROOT="$(dirname "$HERE")"
TOOL="$(cd "${1:-$ROOT/dist}" 2>/dev/null && pwd)"
[ -x "$TOOL/agentenv" ] || { echo "no agentenv program in ${1:-$ROOT/dist}; run: make build"; exit 1; }
OUT="$HERE/out"; rm -rf "$OUT"; mkdir -p "$OUT/shared"
fail=0
for h in A B C D; do   # A leaves a declaration in /shared that B rebuilds from, so the order matters
  if docker run --rm -v "$TOOL:/tool:ro" -v "$HERE:/t:ro" -v "$OUT/shared:/shared" nixos/nix bash "/t/host$h.sh" > "$OUT/host$h.txt" 2>&1
  then echo "host$h   ok"; else echo "host$h   FAILED  (tests/out/host$h.txt)"; fail=1; fi
done
# The restore test needs the experiment image, which carries a pinned package index (eval/Dockerfile).
if docker image inspect agentenv-eval >/dev/null 2>&1; then
  docker run --rm -v "$TOOL:/tool:ro" -v "$HERE:/t:ro" agentenv-eval bash -c \
    'git config --global --add safe.directory "*"; export AGENTENV_NIXPKGS="$(cat /etc/agentenv-nixpkgs)" AGENTENV_INDEX_DB="$(cat /etc/agentenv-indexdb)"; python3 /t/restore_test.py' > "$OUT/restore.txt" 2>&1
  if tail -1 "$OUT/restore.txt" | grep -q '"failed": 0'; then echo "restore ok      $(tail -1 "$OUT/restore.txt" | grep -o '"checks": [0-9]*')"
  else echo "restore FAILED  (tests/out/restore.txt)"; fail=1; fi
else echo "restore skipped: image agentenv-eval is not built"; fi
exit $fail
