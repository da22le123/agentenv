#!/usr/bin/env python3
"""Re-score a finished run from its saved replies and machine states (no agent is run).
Used when the answer checker or the scoring rules were corrected after the run.   usage: rejudge.py <run-id>"""
import json, sys
from pathlib import Path
import run
rundir = run.HERE / "results" / sys.argv[1]
tasks = {t["id"]: t for t in json.loads((rundir / "tasks.json.as-used").read_text())} if (rundir / "tasks.json.as-used").exists() else {t["id"]: t for t in json.loads((run.HERE / "tasks.json").read_text())}
recs = [json.loads(p.read_text()) for p in sorted(rundir.glob("*/record.json"))]
# tools the machine shipped with = tools present on the baseline's fresh second machine before the agent acted
shipped = {}
for r in recs:
    p = rundir / r["case"] / "state3pre.json"
    if r["arm"] == "baseline" and p.exists():
        shipped[r["task"]] = [n for n, b in json.loads(p.read_text())["bins"].items() if b["path"]]
changed = 0
for r in recs:
    if "harness_error" in r: continue
    d = rundir / r["case"]; t = tasks[r["task"]]; already = shipped.get(r["task"], [])
    st = {n: json.loads((d / f"{n}.json").read_text()) for n in ("state1", "state2", "state3pre", "state3")}
    before = json.dumps(r, sort_keys=True)
    for k, sname in (("t1", "state1"), ("t2", "state2"), ("t3", "state3")):
        turn = json.loads((d / f"turn{k[1]}.json").read_text())
        r[k]["ok"] = run.answer_ok(turn, t["expect"], t.get("forbid", []), st[sname]["file_ok"])
    _, b1 = run.present(st["state2"]["bins"], already); _, b2 = run.present(st["state3pre"]["bins"], already)
    r["already_on_machine"] = already; r.setdefault("rebuild_failed", False)
    r["present_after_rebuild"] = bool(b2); r["same_version_after_rebuild"] = bool(b1 and b2 and b1["version"] == b2["version"])
    changed += before != json.dumps(r, sort_keys=True)
(rundir / "records.rejudged.jsonl").write_text("\n".join(json.dumps(r) for r in recs) + "\n")
s = run.summary(recs); (rundir / "summary.rejudged.md").write_text(s + "\n")
print(f"{changed} of {len(recs)} records changed\n"); print(s)
