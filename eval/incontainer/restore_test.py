#!/usr/bin/env python3
"""Restore and undo, tested exhaustively on scripted histories (no model involved). Runs inside the experiment image.
For every history: build it change by change with both writers, then
  RESTORE to every earlier version and check the machine is exactly as it was there;
  UNDO every single change and check only that change is gone.
Prints one line per failed check and a JSON summary on the last line."""
import hashlib, json, os, re, subprocess, sys, time
HOME = "/root/.agentenv"; DECL = HOME + "/decl"; BIN = HOME + "/profile/bin"
YQ = "https://github.com/mikefarah/yq/releases/download/v%s/yq_linux_arm64"
FZF = "https://github.com/junegunn/fzf/releases/download/v0.55.0/fzf-0.55.0-linux_arm64.tar.gz"
JQ171 = "https://github.com/jqlang/jq/releases/download/jq-1.7.1/jq-linux-arm64"
CMD = {"ripgrep": "rg", "poppler-utils": "pdftotext"}          # package -> its command, where they differ
# (writer, operation...)   A = agent, D = developer
HISTORIES = {
 "h1": [("A","add","jq"), ("D","add","ripgrep"), ("A","add","yq","--url",YQ%"4.44.3"), ("D","add","yq","--url",YQ%"4.45.1"), ("A","remove","ripgrep"), ("A","add","fzf","--url",FZF)],
 "h2": [("A","add","fd"), ("A","add","bat"), ("D","remove","fd"), ("A","add","lz4"), ("D","add","fd"), ("A","add","jq"), ("A","add","jq","--url",JQ171)],
 "h3": [("D","add","lzip"), ("D","add","tree"), ("A","add","hyperfine"), ("A","remove","tree"), ("A","add","zstd"), ("D","add","tree")],
 "h4": [("A","add","jq"), ("A","add","yq","--url",YQ%"4.44.3"), ("A","add","yq","--url",YQ%"4.45.1"), ("D","add","ripgrep"), ("A","remove","jq"), ("D","add","bat")],
 "h5": [("D","add","fd","bat"), ("A","add","lz4"), ("A","remove","bat"), ("A","add","fzf","--url",FZF), ("D","add","tree"), ("A","remove","lz4")],
}
fails = []; stats = {"restores": 0, "restore_ms": [], "undos_applied": 0, "undos_refused": 0, "rebuild_checks": 0, "checks": 0}
def sh(cmd, writer="developer", home=HOME, check=False):
    env = dict(os.environ, AGENTENV_WRITER=writer, AGENTENV_HOME=home, PATH=home + "/profile/bin:" + os.environ["PATH"])
    r = subprocess.run(cmd, shell=isinstance(cmd, str), capture_output=True, text=True, env=env)
    if check and r.returncode: raise RuntimeError(f"{cmd}: {r.stdout}{r.stderr}"[-400:])
    return r
def ae(*a, writer="developer", home=HOME, check=True): return sh(["agentenv", *a], writer, home, check)
def cid(home=HOME): return os.path.basename(os.path.realpath(home + "/profile"))
def head(): return sh(f"git -C {DECL} rev-parse HEAD").stdout.strip()
def log(): return sh(f"git -C {DECL} log --format='%H|%an|%ad|%s' --date=iso-strict").stdout.strip().splitlines()
def declared():
    d = {}
    for f in sorted(os.listdir(DECL + "/software")):
        if f.endswith(".json"): d[f[:-5]] = json.load(open(f"{DECL}/software/{f}")).get("url", "")
    return d
def runs(name):
    c = CMD.get(name, name); p = f"{BIN}/{c}"
    if not os.path.exists(p): return None
    r = subprocess.run([p, "--version"], capture_output=True, text=True)
    return (r.stdout + r.stderr).strip().splitlines()[0] if (r.stdout + r.stderr).strip() else ""
def workspace_sum():
    h = hashlib.sha256()
    for root, _, files in sorted(os.walk("/work")):
        for f in sorted(files): h.update(open(os.path.join(root, f), "rb").read())
    return h.hexdigest()
def check(ok, what):
    stats["checks"] += 1
    if not ok: fails.append(what); print("FAIL", what, flush=True)
def state_ok(label, snap):
    """The machine equals a recorded snapshot: same contents id, same entries, every tool runs at the recorded version, nothing extra."""
    check(cid() == snap["cid"], f"{label}: contents id differs")
    check(declared() == snap["declared"], f"{label}: declared entries differ")
    for n, v in snap["versions"].items(): check(runs(n) == v, f"{label}: {n} reports {runs(n)!r}, expected {v!r}")
    extra = set(os.listdir(BIN)) if os.path.isdir(BIN) else set()
    check(extra == snap["bin"], f"{label}: commands on the path differ")
def snapshot():
    d = declared()
    return {"version": head(), "cid": cid(), "declared": d, "versions": {n: runs(n) for n in d}, "bin": set(os.listdir(BIN)) if os.path.isdir(BIN) else set()}

for hname, ops in HISTORIES.items():
    subprocess.run("rm -rf /root/.agentenv /work /tmp/fresh-*; mkdir -p /work/notes", shell=True)
    ae("init"); ae("mode", "open")
    open("/work/notes/a.txt", "w").write("the agent's own file\n"); open("/work/result.csv", "w").write("x,y\n1,2\n")
    wsum = workspace_sum()
    snaps = [snapshot()]
    for w, *op in ops:
        ae(*op, writer={"A": "agent", "D": "developer"}[w]); snaps.append(snapshot())
    check(len({s["version"] for s in snaps}) == len(snaps), f"{hname}: a change left no new version")
    final = snaps[-1]
    # ---- RESTORE to every earlier version
    for k, snap in enumerate(snaps[:-1]):
        before_log = log()
        r = ae("restore", snap["version"][:10])
        stats["restores"] += 1
        m = re.search(r"(\d+) ms\]", r.stdout); stats["restore_ms"].append(int(m.group(1)) if m else -1)
        L = f"{hname} restore->v{k}"
        state_ok(L, snap)
        check(workspace_sum() == wsum, f"{L}: the workspace files changed")
        after_log = log()
        check(after_log[1:] == before_log, f"{L}: earlier history was altered")
        top = after_log[0].split("|", 3)
        check(top[1] == "developer" and bool(top[2]) and "restore to" in top[3], f"{L}: history entry lacks writer/time/what")
        if k in (0, len(snaps) // 2):       # a fresh environment built from that version alone must be identical
            fresh = f"/tmp/fresh-{hname}-{k}"
            ae("init", "--from", DECL, "--rev", snap["version"], home=fresh); stats["rebuild_checks"] += 1
            check(cid(fresh) == snap["cid"], f"{L}: a fresh rebuild from that version has a different contents id")
        ae("undo")                          # take the restore back
        state_ok(f"{L} then undo", final)
    # ---- UNDO every single change, one at a time
    versions = [s["version"] for s in snaps[1:]]
    for i, v in enumerate(versions):
        L = f"{hname} undo change {i+1} ({' '.join(ops[i][1:3])})"
        h0 = head()
        r = ae("undo", v[:10], check=False)
        if r.returncode:                    # refused: a later change touched the same entry. Nothing may have changed.
            stats["undos_refused"] += 1
            state_ok(L + " [refused]", final)
            continue
        if head() == h0:                    # the change was already taken back by a later one: undo must do nothing
            stats["undos_no_effect"] = stats.get("undos_no_effect", 0) + 1
            state_ok(L + " [no longer in effect]", final)
            continue
        stats["undos_applied"] += 1
        w, verb, *names = ops[i]; names = [n for n in names if not n.startswith("--") and not n.startswith("http")]
        now = declared()
        if verb == "add" and snaps[i]["declared"].keys().isdisjoint(names):      # a plain add: its tools must be gone
            for n in names: check(n not in now and runs(n) is None, f"{L}: {n} is still there")
        if verb == "remove":
            for n in names: check(n in now and runs(n) is not None, f"{L}: {n} did not come back")
        for n in final["declared"]:
            if n not in names: check(runs(n) == final["versions"][n], f"{L}: {n}, which was not undone, changed or broke")
        check(workspace_sum() == wsum, f"{L}: the workspace files changed")
        ae("undo")
        state_ok(L + " then undo", final)
ms = sorted(x for x in stats["restore_ms"] if x >= 0)
print(json.dumps({"histories": len(HISTORIES), "changes": sum(len(o) for o in HISTORIES.values()), "restores": stats["restores"],
                  "restore_ms_median": ms[len(ms)//2] if ms else None, "restore_ms_max": ms[-1] if ms else None,
                  "fresh_rebuild_checks": stats["rebuild_checks"], "undos_applied": stats["undos_applied"], "undos_refused": stats["undos_refused"], "undos_no_longer_in_effect": stats.get("undos_no_effect", 0),
                  "checks": stats["checks"], "failed": len(fails), "failures": fails[:20]}))
