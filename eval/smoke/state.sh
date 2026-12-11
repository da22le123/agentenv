export PATH=/root/.agentenv/profile/bin:$PATH; hash -r
agentenv status; echo "history:"; agentenv history
echo "guard log:"; cat /root/.agentenv/guard.jsonl 2>/dev/null | cut -c1-200 || true; [ -f /root/.agentenv/guard.jsonl ] || echo "  (none)"
echo "present: jq=$(command -v jq || echo no)  rg=$(command -v rg || echo no)"
