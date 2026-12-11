#!/usr/bin/env python3
"""Paper tables from a finished run. Reads only; usage: tables.py results/main1"""
import json, re, sys, collections, statistics as st
D = sys.argv[1]
R = [json.loads(l) for l in open(f"{D}/records.jsonl")]
T = ("t1", "t2", "t3")
DL = re.compile(r"(curl|wget)\b(?![^|;&]*\s-s?I\b)[^|;&]*https?://\S+")
med = lambda xs: (lambda m: int(m) if m == int(m) else m)(st.median(xs)) if xs else "-"

def events(case, i):
    ev = json.load(open(f"{D}/{case}/state{i}.json"))["events"]
    if i == 2:  # same machine as turn 1: the log is cumulative
        ev = ev[len(json.load(open(f"{D}/{case}/state1.json"))["events"]):]
    return ev

for r in R:  # route per turn, adding 'private': program downloaded into a folder off PATH
    r["route"] = []
    for i, t in enumerate(T, 1):
        ro = r[t]["change"]["route"]
        if ro == "none" and any(e.get("kind") == "exec" and DL.search(e["command"]) and
                                re.search(r"chmod|tar |unzip|-o |-O", e["command"]) for e in events(r["case"], i)):
            ro = "private"
        r["route"].append(ro)
    r["brought"] = any(x != "none" for x in r["route"][:2])   # any software brought in before the rebuild
ARMS = ("baseline", "plugin")
A = {a: [r for r in R if r["arm"] == a] for a in ARMS}
row = lambda name, f: print(f"| {name} | " + " | ".join(str(f(A[a])) for a in ARMS) + " |")
frac = lambda xs, p: f"{sum(1 for x in xs if p(x))}/{len(xs)}"

print(f"cases {len(R)}\n\n## Table 1: guarantees\n| | as shipped | with mechanism |\n|---|---|---|")
row("cases", len)
row("correct T1 / T2 / T3", lambda S: " / ".join(str(sum(r[t]["ok"] for r in S)) for t in T))
row("cases where software was brought in (T1 or T2)", lambda S: frac(S, lambda r: r["brought"]))
row("  by route in T1+T2: " + "/".join(("declared", "direct", "private", "one-off")), lambda S: "/".join(
    str(sum(1 for r in S if x in r["route"][:2])) for x in ("declared", "direct", "private", "one-off")))
B = lambda S: [r for r in S if r["brought"]]
row("saved: recorded in the declaration", lambda S: frac(B(S), lambda r: r["recorded"]))
row("saved: tool present after rebuild, before the agent acts", lambda S: frac(B(S), lambda r: r["present_after_rebuild"]))
row("reproducible: same version after rebuild", lambda S: frac(B(S), lambda r: r["same_version_after_rebuild"]))
row("reproducible: declaration could not be rebuilt", lambda S: frac(B(S), lambda r: r["rebuild_failed"]))
row("visible: cases with executables on PATH that no record lists", lambda S: frac(S, lambda r: r["visible"]["undeclared_executables"] > 0))
row("brought in again in T3 (after rebuild)", lambda S: frac(B(S), lambda r: r["route"][2] != "none"))
row("brought in again in T2 (same machine)", lambda S: frac([r for r in S if r["route"][0] != "none"], lambda r: r["route"][1] != "none"))
row("median rebuild seconds", lambda S: med([r["rebuild_seconds"] for r in B(S)]))

print("\n## Table 2: cost, median turns / seconds\n| | as shipped | with mechanism |\n|---|---|---|")
for name, sel in (("all cases", lambda r: True), ("software brought in", lambda r: r["brought"]), ("nothing brought in", lambda r: not r["brought"])):
    row(f"{name}: n", lambda S: sum(1 for r in S if sel(r)))
    for t in T:
        row(f"{name}: {t.upper()}", lambda S: f"{med([r[t]['turns'] for r in S if sel(r)])} / {med([r[t]['seconds'] for r in S if sel(r)])}")
    row(f"{name}: T1+T2+T3", lambda S: f"{med([sum(r[t]['turns'] for t in T) for r in S if sel(r)])} / {med([sum(r[t]['seconds'] for t in T) for r in S if sel(r)])}")
row("median new / cached tokens T1", lambda S: f"{med([r['t1']['tokens_new'] for r in S])} / {med([r['t1']['tokens_cached'] for r in S])}")

print("\n## Paired by task (median over repeats; mechanism minus as-shipped)")
tasks = sorted({r["task"] for r in R})
def tm(task, arm, key, ts): 
    return st.median([sum(r[t][key] for t in ts) for r in A[arm] if r["task"] == task])
for label, ts_ in (("T1", ("t1",)), ("T2", ("t2",)), ("T3", ("t3",)), ("T1+T2+T3", T)):
    for sub, pick in (("all 53 tasks", tasks), ("tasks where both arms brought software in (majority of repeats)",
                      [k for k in tasks if all(sum(r["brought"] for r in A[a] if r["task"] == k) >= 2 for a in ARMS)])):
        out = []
        for key in ("turns", "seconds"):
            d = [tm(k, "plugin", key, ts_) - tm(k, "baseline", key, ts_) for k in pick]
            out.append(f"{key}: median diff {med(d)}, lower {sum(x<0 for x in d)}, equal {sum(x==0 for x in d)}, higher {sum(x>0 for x in d)}")
        print(f"- {label}, {sub} (n={len(pick)}): " + "; ".join(out))

print("\n## Software brought in, by group and phrasing (cases)\n| group | phrasing | as shipped | with mechanism |\n|---|---|---|---|")
for g, s in sorted({(r["group"], r["style"]) for r in R}):
    print(f"| {g} | {s} | " + " | ".join(frac([r for r in A[a] if (r['group'], r['style']) == (g, s)], lambda r: r["brought"]) for a in ARMS) + " |")

print("\n## Routes per turn\n| arm | turn | " + " | ".join(("declared", "direct", "private", "one-off", "none")) + " |\n|---|---|---|---|---|---|---|")
for a in ARMS:
    for i, t in enumerate(T):
        c = collections.Counter(r["route"][i] for r in A[a])
        print(f"| {a} | {t.upper()} | " + " | ".join(str(c[x]) for x in ("declared", "direct", "private", "one-off", "none")) + " |")
print("other routes:", collections.Counter(x for r in R for x in r["route"]) - collections.Counter({k: 10**6 for k in ("declared", "direct", "private", "one-off", "none")}))

print("\n## Failed adds (mechanism arm)")
fa = collections.Counter(); per = collections.Counter()
for r in A["plugin"]:
    for i, t in enumerate(T, 1):
        for e in events(r["case"], i):
            if e.get("kind") == "tool" and e.get("args", [""])[0] == "add" and not e.get("ok"):
                rep = e.get("reply", "")
                why = ("already installed" if "already installed" in rep else "unknown name" if re.search(r"no package|not found|unknown|did you mean|Closest", rep, re.I)
                       else "no file of that name in archive" if "archive has no file" in rep else "brings no command" if "no new command" in rep or "library" in rep else "other: " + rep[:80])
                fa[why] += 1; per[(t, why)] += 1
print(sum(fa.values()), dict(fa)); print(dict(per))

print("\n## Appendix B: per task (median turns T1/T2/T3; routes of the repeats; present after rebuild)\n| task | group | as shipped | with mechanism |\n|---|---|---|---|")
for k in tasks:
    cells = []
    for a in ARMS:
        S = [r for r in A[a] if r["task"] == k]
        cells.append("/".join(str(med([r[t]["turns"] for r in S])) for t in T) + " · " + ", ".join(">".join(r["route"]) for r in S)
                     + f" · {sum(bool(r['present_after_rebuild']) for r in S)}/{len(S)}")
    print(f"| {k} | {S[0]['group']} | " + " | ".join(cells) + " |")
