# turn.sh <label> <prompt>   one agent turn in a new session; prints a short summary
L="$1"; S=$(date +%s)
openclaw agent exec --cwd /work --json --model "${MODEL:-anthropic/claude-sonnet-5}" "$2" > /out/$L.json 2> /out/$L.err
RC=$?; T=$(( $(date +%s) - S ))
node -e '
const d=JSON.parse(require("fs").readFileSync("/out/'$L'.json","utf8"));
const u=d.usage||{}, t=d.toolSummary||{};
console.log("['$L'] exit='$RC' '$T's turns="+d.assistantTurns+" tokens="+(u.total??"?")+" tools="+JSON.stringify(t.tools||[])+" failures="+(t.failures??"?"));
console.log("  reply: "+String(d.final||(d.error&&d.error.message)||"").replace(/\s+/g," ").slice(0,330));'
