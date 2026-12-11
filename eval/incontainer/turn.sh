# turn.sh <n> <prompt>     one agent turn in a new session; result in /out/turn<n>.json
S=$(date +%s)
openclaw agent exec --cwd /work --json --model "${MODEL:-anthropic/claude-sonnet-5}" "$2" > /out/turn$1.json 2> /out/turn$1.err
echo "{\"exit\": $?, \"seconds\": $(( $(date +%s) - S ))}" > /out/turn$1.meta.json
