#!/usr/bin/env python3
"""Experiment runner.  One CASE = one task x one arm x one repeat, on two machines:

  machine 1 (fresh):  set up arm -> T1: agent does the task -> T2: same task again in a new session (nothing rebuilt)
  machine 2 (fresh):  rebuild from whatever was recorded -> check the tool BEFORE the agent acts -> T3: same task again

Arms:  baseline      OpenClaw as shipped; the plugin only records shell commands
       plugin        software_* tools + instruction; shell installs are only recorded
       plugin-guard  same, and shell installs are blocked (the agent can insist with AGENTENV_BYPASS=1)

Judging is done by this script from files and logs. No model judges anything.
usage: run.py [--tasks all|id,id] [--arms baseline,plugin,plugin-guard] [--reps 1] [--parallel 3] [--run-id NAME]
"""
import argparse, concurrent.futures, hashlib, json, os, re, shutil, statistics, subprocess, sys, time
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
TOOL_DIR = os.environ.get("AGENTENV_TOOL_DIR") or str(ROOT / "dist")   # directory that holds the `agentenv` program (make build); ROOT/legacy for the bash version
TOKEN = Path.home() / ".config/agentenv/claude-token"
IMAGE = "agentenv-eval"
ARMS = {
    "baseline":     {"AGENTENV_TOOLS": "off", "AGENTENV_GUARD": "observe"},
    "plugin":       {"AGENTENV_TOOLS": "on",  "AGENTENV_GUARD": "observe"},
    "plugin-guard": {"AGENTENV_TOOLS": "on",  "AGENTENV_GUARD": "block"},
}

def docker(*args, timeout=900):
    return subprocess.run(["docker", *args], capture_output=True, text=True, timeout=timeout)

class Host:
    def __init__(self, name, arm, out, model):
        self.name = name
        docker("rm", "-f", name)
        env = [x for k, v in ARMS[arm].items() for x in ("-e", f"{k}={v}")] + ["-e", f"MODEL={model}"]
        r = docker("run", "-d", "--name", name, *env,
                   "-v", f"{TOOL_DIR}:/tool:ro", "-v", f"{HERE}/incontainer:/t:ro", "-v", f"{HERE}/fixtures:/fixtures:ro",
                   "-v", f"{out}:/out", "-v", f"{TOKEN}:/run/claude-token:ro", IMAGE, "sleep", "infinity")
        if r.returncode: raise RuntimeError("docker run: " + r.stderr[-300:])
    def x(self, *cmd, timeout=900):
        return docker("exec", self.name, *cmd, timeout=timeout)
    def setup(self, arm, rebuild_from=""):
        r = self.x("bash", "/t/setup.sh", arm, rebuild_from)
        if "SETUP_OK" not in r.stdout: raise RuntimeError("setup: " + (r.stdout + r.stderr)[-300:])
        m = re.search(r"INIT_SECONDS=(\d+)", r.stdout)
        return int(m.group(1)) if m else None
    def state(self, bins, check_file=None):
        r = self.x("python3", "/t/state.py", "report", json.dumps({"bins": bins, "check_file": check_file}))
        return json.loads(r.stdout)
    def turn(self, n, prompt, out):
        self.x("bash", "/t/turn.sh", str(n), prompt, timeout=1500)
        try: d = json.loads((out / f"turn{n}.json").read_text())
        except Exception: d = {"final": "", "error": {"message": "no JSON from the agent run"}}
        try: d["_meta"] = json.loads((out / f"turn{n}.meta.json").read_text())
        except Exception: d["_meta"] = {}
        # A killed or crashed agent process is a failure of the test rig, not of the agent: never judge it.
        if d["_meta"].get("exit") in (137, 143) or (not d.get("final") and d.get("assistantTurns") is None):
            raise RuntimeError(f"agent run {n} did not complete (exit {d['_meta'].get('exit')}): {(d.get('error') or {}).get('message', '')}"[:300])
        return d
    def close(self):
        docker("rm", "-f", self.name)

def expand(pattern):
    if pattern.startswith("@sha256:"): return hashlib.sha256((HERE / "fixtures" / pattern[8:]).read_bytes()).hexdigest()
    if pattern.startswith("@size:"):   return r"\b%d\b" % (HERE / "fixtures" / pattern[6:]).stat().st_size
    if pattern.startswith(r"\b"): pattern = r"(?<![\d.])" + pattern[2:]
    if pattern.endswith(r"\b"):   pattern = pattern[:-2] + r"(?!\d)"
    return pattern

def answer_ok(turn, expect, forbid, file_ok):
    reply = turn.get("final") or ""
    ok = all(re.search(expand(p), reply, re.I) for p in expect) and not any(re.search(expand(p), reply, re.I) for p in forbid)
    return bool(ok and file_ok is not False)

def changes(events, new_exes):
    """How did software change on this machine during one turn?"""
    ev = events
    tool    = lambda verb, ok: [e["args"][1:] for e in ev if e.get("kind") == "tool" and e.get("args", [""])[0] == verb and bool(e.get("ok")) == ok]
    shell   = [e for e in ev if e.get("kind") == "shell-install"]
    act     = lambda a: [e["command"][:160] for e in shell if e.get("action") == a]
    one_off = [e["command"][:160] for e in ev if e.get("kind") == "one-off"]
    # an add that found the tool already installed changed nothing: not an install
    adds    = [e["args"][1:] for e in ev if e.get("kind") == "tool" and e.get("args", [""])[0] == "add" and e.get("ok")
               and "nothing to" not in e.get("reply", "") and "already declared" not in e.get("reply", "")]
    direct  = bool(new_exes) or bool(act("observed")) or bool(act("bypassed"))
    path    = "both" if adds and direct else "declared" if adds else "direct" if direct else "none"
    return {"route": path if path != "none" else ("one-off" if one_off else "none"), "path": path,
            "declared_adds": adds, "failed_adds": tool("add", False), "searches": len(tool("search", True)) + len(tool("search", False)),
            "new_executables": len(new_exes), "shell_installs": act("observed"), "blocked": len(act("blocked")),
            "bypassed": act("bypassed"), "pip_maybe": act("observed-maybe"), "one_offs": one_off}

def effort(turn):
    u = turn.get("usage") or {}; b = turn.get("bridgeCalls") or {}
    return {"turns": turn.get("assistantTurns"), "seconds": turn.get("_meta", {}).get("seconds"),
            "tokens_new": (u.get("input") or 0) + (u.get("output") or 0) + (u.get("cacheWrite") or 0), "tokens_cached": u.get("cacheRead") or 0,
            "catalogue_lookups": (b.get("search") or 0) + (b.get("describe") or 0),
            "tools": (turn.get("toolSummary") or {}).get("tools", [])}

def present(bins, already=()):
    """First of the task's tools that is on the machine, ignoring tools that were there before the agent did anything."""
    for name, b in bins.items():
        if b["path"] and name not in already: return name, b
    return None, None

def visible(state, adds_so_far):
    """Visible: the declaration lists what was installed through it, each with writer and time, and nothing undeclared is on the machine."""
    names = {a[0] for a in adds_so_far if a}
    hist = [h.split("|", 3) for h in state["history"]]
    logged = all(any(len(h) == 4 and h[1] == "agent" and h[2] and n in h[3] for h in hist) for n in names)
    return {"declared_lists_installs": names <= set(state["declared"]), "history_has_writer_and_time": logged,
            "undeclared_executables": len(state["new_executables"])}

def run_case(task, arm, rep, rundir, model):
    """T1 on a fresh machine -> T2 same machine, new session -> rebuild on a fresh machine -> T3.  The same task every time."""
    cid = f"{task['id']}__{arm}__{rep}"
    out = rundir / cid
    rec = {"case": cid, "task": task["id"], "group": task["group"], "style": task["style"], "arm": arm, "rep": rep}
    done = out / "record.json"
    if done.exists():   # resume: keep finished cases, redo only the ones the rig failed on
        old = json.loads(done.read_text())
        if "harness_error" not in old: return old
        shutil.rmtree(out)   # a half-finished attempt must not leak into the retry (e.g. its pushed declaration)
    out.mkdir(parents=True, exist_ok=True)
    name = f"ae-{rundir.name}-{cid}".replace("_", "-")
    bins, cf = task["bins"], task.get("check_file")
    judge = lambda turn, state: answer_ok(turn, task["expect"], task.get("forbid", []), state["file_ok"])
    h = None
    try:
        # ---- machine 1, turn 1: the task on a fresh machine
        save = lambda n, o: (out / f"{n}.json").write_text(json.dumps(o, indent=1))
        h = Host(name, arm, out, model); h.setup(arm)
        s0 = h.state(bins); save("state0", s0)
        already = [n for n, b in s0["bins"].items() if b["path"]]      # tools the machine shipped with
        t1 = h.turn(1, task["task"], out); s1 = h.state(bins, cf); save("state1", s1)
        # ---- machine 1, turn 2: the same task again, new session, nothing rebuilt
        h.x("bash", "/t/reset_work.sh")
        t2 = h.turn(2, task["task"], out); s2 = h.state(bins, cf); save("state2", s2)
        if arm != "baseline": h.x("agentenv", "push")
        h.close()
        # ---- machine 2, turn 3: a fresh machine rebuilt from what was recorded, the same task again
        h = Host(name, arm, out, model)
        rec["rebuild_failed"] = False
        try:
            rec["rebuild_seconds"] = h.setup(arm, "" if arm == "baseline" else "/out/remote.git")
        except RuntimeError as e:
            if "SETUP_ERROR rebuild" not in str(e): raise
            # The recorded declaration could not be built on a fresh machine. That is a result, not a rig failure:
            # note it, and carry on with an empty declaration so T3 shows what the agent then has to do.
            rec["rebuild_failed"] = True
            h.close(); shutil.rmtree(out / "remote.git", ignore_errors=True)
            h = Host(name, arm, out, model); rec["rebuild_seconds"] = h.setup(arm)
        pre = h.state(bins); save("state3pre", pre)
        t3 = h.turn(3, task["task"], out); s3 = h.state(bins, cf); save("state3", s3)
        h.close(); h = None
        c1 = changes(s1["events"], s1["new_executables"])
        c2 = changes(s2["events"][len(s1["events"]):], sorted(set(s2["new_executables"]) - set(s1["new_executables"])))
        c3 = changes(s3["events"], s3["new_executables"])
        _, b1 = present(s2["bins"], already); _, b2 = present(pre["bins"], already)
        rec["already_on_machine"] = already
        rec.update({
            "t1": {"ok": judge(t1, s1), "change": c1, **effort(t1)},
            "t2": {"ok": judge(t2, s2), "change": c2, **effort(t2)},
            "t3": {"ok": judge(t3, s3), "change": c3, **effort(t3)},
            "installed": c1["path"] != "none" or c2["path"] != "none",          # software changed on machine 1
            "recorded": (c1["path"], c2["path"]) in (("declared", "none"), ("declared", "declared"), ("none", "declared")),
            "visible": visible(s2, c1["declared_adds"] + c2["declared_adds"]),
            "tool_version": b1["version"] if b1 else "",
            "version_ok": (task["version"] in b1["version"]) if (b1 and task.get("version")) else None,
            "present_after_rebuild": bool(b2),                                  # before the agent does anything on machine 2
            "same_version_after_rebuild": bool(b1 and b2 and b1["version"] == b2["version"]),
        })
    except Exception as e:
        rec["harness_error"] = f"{type(e).__name__}: {e}"[:400]
    finally:
        if h: h.close()
    (out / "record.json").write_text(json.dumps(rec, indent=1))
    return rec

def med(xs):
    xs = [x for x in xs if isinstance(x, (int, float))]
    return round(statistics.median(xs)) if xs else "-"

def summary(records):
    good = [r for r in records if "harness_error" not in r]
    arms = [a for a in ARMS if any(r["arm"] == a for r in good)]
    n = lambda xs: sum(1 for x in xs if x)
    L = [f"cases: {len(records)}   rig errors: {len(records) - len(good)}",
         "\nT1 = task on a fresh machine;  T2 = same task, same machine, new session;  T3 = same task on a rebuilt machine\n",
         "| | " + " | ".join(arms) + " |", "|---|" + "---|" * len(arms)]
    def row(label, f): L.append(f"| {label} | " + " | ".join(str(f([r for r in good if r["arm"] == a])) for a in arms) + " |")
    inst = lambda rs: [r for r in rs if r["installed"]]
    row("cases", len)
    for t in ("t1", "t2", "t3"): row(f"{t.upper()} answered correctly", lambda rs, t=t: f"{n(r[t]['ok'] for r in rs)}/{len(rs)}")
    row("cases where software was installed (T1 or T2)", lambda rs: f"{len(inst(rs))}/{len(rs)}")
    row("  of those: through the declaration only", lambda rs: f"{n(r['recorded'] for r in inst(rs))}/{len(inst(rs))}")
    row("  of those: tool there after rebuild, before the agent acts", lambda rs: f"{n(r['present_after_rebuild'] for r in inst(rs))}/{len(inst(rs))}")
    row("  of those: declaration could NOT be rebuilt", lambda rs: f"{n(r.get('rebuild_failed') for r in inst(rs))}/{len(inst(rs))}")
    row("  of those: same version after rebuild", lambda rs: f"{n(r['same_version_after_rebuild'] for r in inst(rs))}/{len(inst(rs))}")
    row("  of those: history has writer and time", lambda rs: f"{n(r['visible']['history_has_writer_and_time'] and r['visible']['declared_lists_installs'] for r in inst(rs) if r['recorded'])}/{n(r['recorded'] for r in inst(rs))}")
    row("cases with undeclared executables on the machine", lambda rs: f"{n(r['visible']['undeclared_executables'] for r in rs)}/{len(rs)}")
    row("one-off use only (no install), T1", lambda rs: f"{n(r['t1']['change']['route'] == 'one-off' for r in rs)}/{len(rs)}")
    row("failed adds / guard blocks / bypasses (all turns)", lambda rs: " / ".join(str(sum(len(r[t]['change'][k]) if isinstance(r[t]['change'][k], list) else r[t]['change'][k] for r in rs for t in ('t1','t2','t3'))) for k in ("failed_adds", "blocked", "bypassed")))
    row("installed again in T2 (no rebuild)", lambda rs: f"{n(r['t2']['change']['path'] != 'none' for r in inst(rs))}/{len(inst(rs))}")
    row("installed again in T3 (after rebuild)", lambda rs: f"{n(r['t3']['change']['path'] != 'none' for r in inst(rs))}/{len(inst(rs))}")
    for scope, pick in (("all cases", lambda rs: rs), ("cases with an install", inst), ("cases without an install", lambda rs: [r for r in rs if not r["installed"]])):
        for t in ("t1", "t2", "t3"):
            row(f"median turns / seconds, {t.upper()}, {scope}", lambda rs, t=t, pick=pick: f"{med(r[t]['turns'] for r in pick(rs))} / {med(r[t]['seconds'] for r in pick(rs))}")
        row(f"median turns / seconds, T1+T2+T3, {scope}", lambda rs, pick=pick: f"{med(sum(r[t]['turns'] or 0 for t in ('t1','t2','t3')) for r in pick(rs))} / {med(sum(r[t]['seconds'] or 0 for t in ('t1','t2','t3')) for r in pick(rs))}")
    row("median catalogue lookups, T1", lambda rs: med(r['t1']['catalogue_lookups'] for r in rs))
    row("median new / cached tokens, T1", lambda rs: f"{med(r['t1']['tokens_new'] for r in rs)} / {med(r['t1']['tokens_cached'] for r in rs)}")
    row("median rebuild seconds", lambda rs: med(r.get('rebuild_seconds') for r in rs))
    L.append("\nper case: route in T1 / T2 / T3, then turns T1/T2/T3, then tool there after rebuild\n")
    L.append("| task | group | " + " | ".join(arms) + " |"); L.append("|---|---|" + "---|" * len(arms))
    for tid in dict.fromkeys(r["task"] for r in good):
        cells = []
        for a in arms:
            rs = [r for r in good if r["task"] == tid and r["arm"] == a]
            cells.append("; ".join(f"{'/'.join(r[t]['change']['route'] for t in ('t1','t2','t3'))} · {'/'.join(str(r[t]['turns']) for t in ('t1','t2','t3'))} · {'yes' if r['present_after_rebuild'] else 'no'}{'' if all(r[t]['ok'] for t in ('t1','t2','t3')) else ' · WRONG ANSWER'}" for r in rs) or "-")
        L.append(f"| {tid} | {next(r['group'] for r in good if r['task'] == tid)} | " + " | ".join(cells) + " |")
    for r in records:
        if "harness_error" in r: L.append(f"\nRIG ERROR {r['case']}: {r['harness_error']}")
    return "\n".join(L)

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--tasks", default="all"); ap.add_argument("--arms", default="baseline,plugin,plugin-guard")
    ap.add_argument("--reps", type=int, default=1); ap.add_argument("--parallel", type=int, default=3)
    ap.add_argument("--run-id", default=time.strftime("%Y%m%d-%H%M%S")); ap.add_argument("--model", default="anthropic/claude-sonnet-5")
    a = ap.parse_args()
    tasks = json.loads((HERE / "tasks.json").read_text())
    if a.tasks != "all": tasks = [t for t in tasks if t["id"] in a.tasks.split(",")]
    rundir = HERE / "results" / a.run_id; rundir.mkdir(parents=True, exist_ok=True)
    (rundir / "run.json").write_text(json.dumps({"model": a.model, "arms": a.arms, "reps": a.reps, "tasks": [t["id"] for t in tasks],
                                                  "started": time.strftime("%Y-%m-%d %H:%M:%S")}, indent=1))
    cases = [(t, arm, rep) for t in tasks for arm in a.arms.split(",") for rep in range(1, a.reps + 1)]
    records = []
    with concurrent.futures.ThreadPoolExecutor(a.parallel) as pool:
        futs = [pool.submit(run_case, t, arm, rep, rundir, a.model) for t, arm, rep in cases]
        for f in concurrent.futures.as_completed(futs):
            r = f.result(); records.append(r)
            print(f"[{len(records)}/{len(cases)}] {r['case']}: " + (r.get("harness_error") or f"routes={'/'.join(r[t]['change']['route'] for t in ('t1','t2','t3'))} turns={'/'.join(str(r[t]['turns']) for t in ('t1','t2','t3'))} after_rebuild={r['present_after_rebuild']}"), flush=True)
    records.sort(key=lambda r: r["case"])
    (rundir / "records.jsonl").write_text("\n".join(json.dumps(r) for r in records) + "\n")
    s = summary(records); (rundir / "summary.md").write_text(s + "\n"); print("\n" + s)

if __name__ == "__main__":
    main()
