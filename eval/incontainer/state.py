# state.py snapshot            remember which executables exist now
# state.py report <json>       print the machine's state as JSON; <json> = {"bins": [...], "check_file": {...}|null}
import json, os, subprocess, sys
PROFILE = "/root/.agentenv/profile/bin"
PATH = [PROFILE] + [d for d in os.environ.get("PATH", "").split(":") if d and d != PROFILE]
def exes():
    out = set()
    for d in PATH:
        if d == PROFILE or not os.path.isdir(d): continue
        for f in os.listdir(d):
            p = os.path.join(d, f)
            if os.path.isfile(p) and os.access(p, os.X_OK): out.add(os.path.realpath(p))
    return out
def sh(cmd, t=20):
    try: return subprocess.run(cmd, shell=True, capture_output=True, text=True, timeout=t).stdout.strip()
    except Exception: return ""
if sys.argv[1] == "snapshot":
    os.makedirs("/state", exist_ok=True); json.dump(sorted(exes()), open("/state/exes0.json", "w")); sys.exit(0)
spec = json.loads(sys.argv[2])
before = set(json.load(open("/state/exes0.json")))
decl = "/root/.agentenv/decl"
declared = sorted(f[:-5] for f in os.listdir(decl + "/software") if f.endswith(".json")) if os.path.isdir(decl + "/software") else []
events = []
try:
    for line in open("/root/.agentenv/guard.jsonl"):
        try: events.append(json.loads(line))
        except Exception: pass
except FileNotFoundError: pass
bins = {}
env = dict(os.environ, PATH=":".join(PATH))
for b in spec.get("bins", []):
    path = subprocess.run(["sh", "-c", "command -v " + b], capture_output=True, text=True, env=env).stdout.strip()
    ver = ""
    if path:
        try: ver = (subprocess.run([path, "--version"], capture_output=True, text=True, timeout=20).stdout or "").strip().splitlines()[0][:120]
        except Exception: ver = ""
    bins[b] = {"path": path, "declared_path": path.startswith(PROFILE), "version": ver}
cf = spec.get("check_file"); file_ok = None
if cf:
    try: file_ok = cf["contains"] in open(cf["path"], errors="ignore").read()
    except Exception: file_ok = False
print(json.dumps({
    "new_executables": sorted(exes() - before),
    "declared": declared,
    "history": sh(f"git -C {decl} log --date=iso-strict --format='%h|%an|%ad|%s'").splitlines() if os.path.isdir(decl) else [],
    "events": events, "bins": bins, "file_ok": file_ok}))
