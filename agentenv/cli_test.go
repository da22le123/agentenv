package main

// Tests of whole command lines against a fake Nix and a real git. Each case follows a branch of the bash script
// ../legacy/agentenv; the function it comes from is named where that is not obvious.

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

const unchangedMsg = "agentenv: nothing was installed and the declaration is unchanged\n"

// ---- dispatch (the case at the end of the script)

func TestUsageForHelpAndUnknownCommands(t *testing.T) {
	h := newHost(t)
	for _, args := range [][]string{{}, {"help"}, {"bogus"}, {"--version"}} {
		if r := h.run("", args...); r.code != 0 || r.out != usage || r.err != "" {
			t.Errorf("%v: exit %d, %q %q", args, r.code, r.out, r.err)
		}
	}
}

func TestEveryCommandNeedsInit(t *testing.T) { // need_init
	h := newHost(t)
	for _, c := range []string{"apply", "add", "remove", "update", "undo", "restore", "approve", "deny", "mode", "history", "status", "search", "push", "sync"} {
		h.run("", c, "x").wantFail(t, "agentenv: not initialised; run: agentenv init\n")
	}
}

// ---- init, apply

func TestInit(t *testing.T) { // cmd_init without --from
	h := newHost(t)
	os.WriteFile(h.path+"/tool", nil, 0o755)
	os.WriteFile(h.path+"/notes.txt", nil, 0o644)
	r := h.ok("", "init")
	want := regexp.MustCompile(`^applied [0-9a-f]{7}  \[0 entries, \d+ ms\]\nput this on the agent's PATH: ` + regexp.QuoteMeta(h.home) + `/profile/bin\n$`)
	if !want.MatchString(r.out) || r.err != "" {
		t.Errorf("output %q %q", r.out, r.err)
	}
	read := func(f string) string { b, _ := os.ReadFile(h.home + "/" + f); return string(b) }
	if got := read("decl/flake.nix"); got != strings.Replace(flakeTemplate, "@CHANNEL@", "nixpkgs-unstable", 1) {
		t.Error("flake.nix is not the fixed file with the default channel")
	}
	for f, want := range map[string]string{"decl/channel": "nixpkgs-unstable\n", "decl/software/.keep": "", "baseline": h.path + "/tool\n",
		"indexdb": "github:nix-community/nix-index-database\n", "applied": h.head() + "\n"} {
		if read(f) != want {
			t.Errorf("%s = %q, want %q", f, read(f), want)
		}
	}
	if got := h.git("log", "--format=%an <%ae> %cn: %s"); got != "developer <developer@agentenv> developer: init" { // writer defaults to developer
		t.Errorf("history: %s", got)
	}
	if h.git("ls-files") != "channel\nflake.lock\nflake.nix\nsoftware/.keep" {
		t.Errorf("tracked files: %s", h.git("ls-files"))
	}
	h.run("", "init").wantFail(t, "agentenv: already initialised at "+h.decl+"\n")
}

func TestInitOptionsAndEnvironment(t *testing.T) {
	h := newHost(t)
	h.run("", "init", "--bogus").wantFail(t, "agentenv: init: unknown option --bogus\n")
	h.run("", "init", "--from").wantFail(t, "agentenv: init: --from needs a value\n") // the script stops with bash's "unbound variable" here
	if exists(h.home) {
		t.Error("a refused init left files behind")
	}
	t.Setenv("AGENTENV_NIXPKGS", revB)
	t.Setenv("AGENTENV_INDEX_DB", "github:nix-community/nix-index-database/123")
	h.ok("agent", "init")
	flake, _ := os.ReadFile(h.decl + "/flake.nix")
	channel, _ := os.ReadFile(h.decl + "/channel")
	db, _ := os.ReadFile(h.home + "/indexdb")
	if !strings.Contains(string(flake), `"github:NixOS/nixpkgs/`+revB+`"`) || string(channel) != revB+"\n" || string(db) != "github:nix-community/nix-index-database/123\n" {
		t.Error("AGENTENV_NIXPKGS or AGENTENV_INDEX_DB was not used")
	}
	if h.subjects() != "agent: init" {
		t.Errorf("history: %s", h.subjects())
	}
}

func TestInitWithoutThePackageIndexSaysSoAndLeavesNothing(t *testing.T) { // the script exits here without a message (`nix flake lock` under set -e)
	h := newHost(t)
	h.nix.offline = true
	h.run("", "init").wantFail(t, "agentenv: could not fetch the package index nixpkgs-unstable; nothing was initialised\n")
	if exists(h.home) {
		t.Error("a failed init left files behind")
	}
	h.nix.offline = false
	h.ok("", "init") // and it can simply be tried again
}

func TestInitFromRebuildsTheSameEnvironment(t *testing.T) { // cmd_init --from [--rev]
	a := initHost(t, "open")
	a.ok("agent", "add", "jq")
	old, oldID := a.head(), a.contentsID()
	a.ok("developer", "add", "yq", "--url", yq1)

	b := a.other("b")
	r := b.ok("", "init", "--from", a.decl)
	if !regexp.MustCompile(`^applied [0-9a-f]{7}  \[2 entries, \d+ ms\]\nput this`).MatchString(r.out) {
		t.Errorf("output %q", r.out)
	}
	if b.contentsID() != a.contentsID() || b.bins() != "jq yq" || b.head() != a.head() {
		t.Error("the rebuilt machine differs from the original")
	}
	c := a.other("c")
	c.ok("", "init", "--from", a.decl, "--rev", old)
	if c.contentsID() != oldID || c.bins() != "jq" || c.head() != old {
		t.Error("the machine rebuilt from an older version differs from the original at that version")
	}
	if r := a.other("d").run("", "init", "--from", a.decl+"-missing"); r.code == 0 {
		t.Error("init from a missing repository succeeded")
	}
}

func TestApply(t *testing.T) { // cmd_apply: the environment follows the declaration at HEAD
	h := initHost(t, "")
	os.WriteFile(h.decl+"/software/jq.json", []byte(indexEntry("jq", "")), 0o666) // a change that arrived without this tool
	h.git("add", "-A")
	h.git("-c", "user.name=x", "-c", "user.email=x@x", "commit", "-q", "-m", "by hand")
	if r := h.ok("", "status"); !strings.Contains(r.out, "environment: PENDING, declaration is at "+h.head()[:7]+", environment built from ") {
		t.Errorf("status: %s", r.out)
	}
	h.ok("", "apply").wantOut(t, regexp.MustCompile(`^applied `+h.head()[:7]+`  \[1 entries, \d+ ms\]\n$`))
	if h.bins() != "jq" {
		t.Errorf("commands: %s", h.bins())
	}
	h.nix.commands = nil // now nothing builds
	r := h.run("", "apply")
	if r.code != 1 || !strings.HasSuffix(r.err, "error: cannot build 'jq'\nagentenv: build failed\n") {
		t.Errorf("exit %d: %s", r.code, r.err)
	}
}

// ---- add from the package index

func TestAddFromTheIndex(t *testing.T) { // cmd_add, write_index, transact
	h := initHost(t, "")
	h.ok("agent", "add", "jq").wantOut(t, done("L1 add jq", "agent"))
	if h.entryText("jq") != "{\"kind\":\"nixpkgs\",\"attr\":\"jq\",\"rev\":\"\"}\n" {
		t.Errorf("entry: %q", h.entryText("jq"))
	}
	if got := h.git("log", "-1", "--format=%an <%ae> %cn <%ce>: %s"); got != "agent <agent@agentenv> agent <agent@agentenv>: L1 add jq" {
		t.Errorf("commit: %s", got)
	}
	applied, _ := os.ReadFile(h.home + "/applied")
	if h.bins() != "jq" || string(applied) != h.head()+"\n" {
		t.Error("the environment was not switched to the new version")
	}
	head := h.head()
	if r := h.ok("agent", "add", "jq"); r.out != "jq is already installed; nothing to do.\n" || h.head() != head {
		t.Errorf("second add: %q", r.out)
	}
	r := h.ok("developer", "add", "jq", "ripgrep", "fd") // the ones already there are skipped, the rest are one change
	if !regexp.MustCompile(`^jq is already installed; nothing to do\.\nL1 add ripgrep fd  \[[0-9a-f]{7}, by developer, \d+ ms\]\n$`).MatchString(r.out) {
		t.Errorf("output %q", r.out)
	}
	if h.bins() != "fd jq rg" || h.subjects() != "developer: L1 add ripgrep fd\nagent: L1 add jq\ndeveloper: init" {
		t.Errorf("commands %q, history:\n%s", h.bins(), h.subjects())
	}
}

func TestAddUsageErrors(t *testing.T) { // the option loop and the checks at the top of cmd_add
	h := initHost(t, "")
	head, id := h.head(), h.contentsID()
	const noGit = "agentenv: installing from a git repository is not supported: use the project's release file with --url, or clone the repository into your workspace\n"
	for want, args := range map[string][]string{
		"agentenv: usage: agentenv add <package>..  |  add <name> --url <public download address> [--patch]\n": {},
		"agentenv: bad name: bad!name\n":               {"jq", "bad!name"},
		"agentenv: bad name: a/b\n":                    {"a/b"},
		"agentenv: add: unknown option -x\n":           {"-x", "jq"},
		"agentenv: give exactly one name with --url\n": {"a", "b", "--url", yq1},
		"agentenv: add: --url needs a value\n":         {"yq", "--url"}, // bash: "unbound variable"
	} {
		h.run("agent", append([]string{"add"}, args...)...).wantFail(t, want)
	}
	for _, opt := range []string{"--git", "--rev", "--scripts"} {
		h.run("agent", "add", "neofetch", opt, "github:dylanaraps/neofetch").wantFail(t, noGit)
	}
	h.unchanged("refused adds", head, id)
}

func TestAddUnknownNameSuggests(t *testing.T) { // transact's failure branch, suggest, lookup, providers
	h := initHost(t, "")
	head, id := h.head(), h.contentsID()
	const closest = "Closest matches (use one of these names):\n"
	for name, reply := range map[string]string{
		"nosuchpackage123": "Try: search with the name of the command you need.\n",
		"p7zip-full":       closest + "  p7zip  (package p7zip-1.0)\n",                                                 // without the distribution-style ending
		"JQ":               closest + "  jq  (package jq-1.0)\n",                                                       // lower case
		"pdftotext":        closest + "  poppler-utils  (package poppler-utils-1.0, provides the command pdftotext)\n", // a command name
		// The fixed defect: one variant ("rsvg", "librsvg2") finds nothing, and the script stopped there without a word.
		"rsvg-convert": closest + "  librsvg  (package librsvg-1.0, provides the command rsvg-convert)\n",
		"librsvg2-bin": "Try: search with the name of the command you need.\n",
	} {
		h.run("agent", "add", name).wantFail(t, "No package named '"+name+"' in the index.\n"+reply+unchangedMsg)
		h.unchanged("add "+name, head, id)
	}
	// one unknown name refuses the whole change, the known name next to it included
	h.run("agent", "add", "jq", "nosuchpackage123").wantFail(t, "No package named 'nosuchpackage123' in the index.\nTry: search with the name of the command you need.\n"+unchangedMsg)
	h.unchanged("add jq nosuchpackage123", head, id)
	if isFile(h.decl + "/software/jq.json") {
		t.Error("jq was declared although the change was refused")
	}
}

func TestBuildFailureLeavesTheDeclarationUnchanged(t *testing.T) { // transact: a known name shows the build log; build: its last 6 lines, filtered
	h := initHost(t, "")
	h.ok("agent", "add", "jq")
	head, id := h.head(), h.contentsID()
	h.run("agent", "add", "brokenpkg").wantFail(t, "two\nthree\nfour\nfive\nsix\nerror: cannot build 'brokenpkg'\n"+unchangedMsg)
	h.unchanged("failed build", head, id)
	if h.bins() != "jq" {
		t.Errorf("commands: %s", h.bins())
	}
}

func TestAddWithoutANewCommandIsRefused(t *testing.T) { // NEED_COMMAND in transact
	h := initHost(t, "")
	head, id := h.head(), h.contentsID()
	h.run("agent", "add", "zlib").wantFail(t, "agentenv: this adds no command-line program, so nothing was installed. Libraries (Python, Node and similar packages) are not supported here: add the runtime (python3, nodejs) with this tool and install libraries into the project's own environment (python3 -m venv, npm install).\n")
	h.unchanged("add zlib", head, id)
}

// ---- add from a download address

func TestAddFromURL(t *testing.T) { // cmd_add --url, add_url
	h := initHost(t, "open")
	h.ok("agent", "add", "yq", "--url", yq1).wantOut(t, done("L1 add yq (url)", "agent"))
	want := `{"kind":"url","url":"` + yq1 + `","hash":"sha256-` + jvalue(h.entryText("yq"), "hash")[7:] + `","system":"` + thisSystem() + `","patch":"no"}` + "\n"
	if h.entryText("yq") != want || len(jvalue(h.entryText("yq"), "hash")) < 10 || h.bins() != "yq" {
		t.Errorf("entry %q, commands %q", h.entryText("yq"), h.bins())
	}
	head := h.head()
	if r := h.ok("agent", "add", "yq", "--url", yq1); r.out != "yq is already installed from exactly this address; nothing to do.\n" || h.head() != head {
		t.Errorf("same address again: %q", r.out)
	}
	// url -> url: a replacement brings no new command and is still accepted
	h.ok("agent", "add", "yq", "--url", yq2).wantOut(t, done("L1 replace yq (url)", "agent"))
	if jvalue(h.entryText("yq"), "url") != yq2 {
		t.Errorf("entry %q", h.entryText("yq"))
	}
	// index -> url
	h.ok("agent", "add", "jq")
	h.ok("developer", "add", "jq", "--url", yq1, "--patch").wantOut(t, done("L1 replace jq (url)", "developer"))
	if jvalue(h.entryText("jq"), "kind") != "url" || jvalue(h.entryText("jq"), "patch") != "yes" || h.bins() != "jq yq" {
		t.Errorf("entry %q, commands %q", h.entryText("jq"), h.bins())
	}
	// an archive that holds a file with the entry's name
	h.ok("agent", "add", "fzf", "--url", fzf).wantOut(t, done("L1 add fzf (url)", "agent"))
}

func TestURLRefusals(t *testing.T) { // check_url, add_url
	h := initHost(t, "")
	head, id := h.head(), h.contentsID()
	local := " only exists on this machine or network, so another machine could not rebuild from it. Give the original public download address (for example the release file on the project's site), not a local copy.\n"
	for url, want := range map[string]string{
		"http://example.org/yq":         "agentenv: give a public https download address (got: http://example.org/yq)\n",
		"/tmp/yq":                       "agentenv: give a public https download address (got: /tmp/yq)\n",
		"https://localhost:8080/yq":     "agentenv: localhost" + local,
		"https://192.168.1.4/yq":        "agentenv: 192.168.1.4" + local,
		"https://build.internal/yq":     "agentenv: build.internal" + local,
		"https://example.org/gone":      "agentenv: could not download https://example.org/gone\n",
		"https://example.org/tools.tgz": "agentenv: the archive has no file called 'yq', so there is nothing to install under that name. Programs in it: alpha beta. Call again with one of those as the name.\n",
		docs:                            "agentenv: the archive has no file called 'yq', so there is nothing to install under that name. Programs in it: (none recognised). Call again with one of those as the name.\n",
	} {
		h.run("agent", "add", "yq", "--url", url).wantFail(t, want)
		h.unchanged("add --url "+url, head, id)
	}
	h.ok("agent", "add", "alpha", "--url", "https://example.org/tools.tgz").wantOut(t, done("L1 add alpha (url)", "agent"))
}

// Values with a quote or a backslash are written as proper JSON and read back. The script writes them raw, which
// gives a file neither it nor Nix can read. Ordinary values stay byte for byte what the script writes.
func TestEntriesAndRequestsAreEscaped(t *testing.T) {
	odd := `https://example.org/a"b\c?x=1&y=<2>`
	h := initHost(t, "")
	h.nix.downloads[odd] = ""
	h.ok("developer", "add", "odd", "--url", odd)
	var entry map[string]string
	if err := json.Unmarshal([]byte(h.entryText("odd")), &entry); err != nil || entry["url"] != odd {
		t.Fatalf("entry %s: %v", h.entryText("odd"), err)
	}
	if !strings.Contains(h.entryText("odd"), `?x=1&y=<2>`) { // & < > stay as they are, as the script writes them
		t.Errorf("entry: %s", h.entryText("odd"))
	}
	if r := h.ok("developer", "add", "odd", "--url", odd); r.out != "odd is already installed from exactly this address; nothing to do.\n" {
		t.Errorf("same address again: %q", r.out)
	}
	h.ok("developer", "add", "yq", "--url", yq1)
	h.ok("agent", "add", "yq", "--url", odd) // a request that carries the address
	req := h.pending()[0]
	file, _ := os.ReadFile(h.decl + "/pending/" + req + ".json")
	var request map[string]string
	if err := json.Unmarshal(file, &request); err != nil || request["url"] != odd || request["what"] != "replace yq with the file at "+odd {
		t.Fatalf("request %s: %v", file, err)
	}
	if s := h.ok("", "status"); !strings.Contains(s.out, "WAITING FOR APPROVAL: request "+req+": replace yq with the file at "+odd+", asked by agent at ") {
		t.Errorf("status: %s", s.out)
	}
	h.ok("developer", "approve", req)
	if jvalue(h.entryText("yq"), "url") != odd {
		t.Errorf("entry: %s", h.entryText("yq"))
	}
}

// ---- remove, update

func TestRemove(t *testing.T) { // cmd_remove
	h := initHost(t, "")
	h.ok("developer", "add", "jq", "ripgrep", "fd")
	head, id := h.head(), h.contentsID()
	h.run("developer", "remove").wantFail(t, "agentenv: usage: agentenv remove <name>...\n")
	h.run("developer", "remove", "jq", "nosuch").wantFail(t, "agentenv: nosuch is not declared\n")
	h.unchanged("refused removes", head, id)
	h.ok("developer", "remove", "jq", "fd").wantOut(t, done("L1 remove jq fd", "developer"))
	if h.bins() != "rg" || isFile(h.decl+"/software/jq.json") || h.git("ls-files", "software") != "software/.keep\nsoftware/ripgrep.json" {
		t.Errorf("commands %q, files %q", h.bins(), h.git("ls-files", "software"))
	}
}

// A name given twice counts once. The script writes "L1 add jq jq", and its remove stops at the second `rm`
// with the first entry already deleted from the working tree.
func TestRepeatedNamesCountOnce(t *testing.T) {
	h := initHost(t, "")
	h.ok("developer", "add", "jq", "fd", "jq").wantOut(t, done("L1 add jq fd", "developer"))
	h.ok("agent", "add", "yq", "yq", "--url", yq1).wantOut(t, done("L1 add yq (url)", "agent"))
	r := h.ok("agent", "remove", "fd", "fd") // guarded: a request
	if !strings.Contains(r.out, "approval: remove fd.\n") {
		t.Errorf("request: %s", r.out)
	}
	h.ok("developer", "deny", h.pending()[0])
	h.ok("developer", "remove", "jq", "jq", "fd", "jq").wantOut(t, done("L1 remove jq fd", "developer"))
	if h.bins() != "yq" || h.git("status", "--porcelain") != "" {
		t.Errorf("commands %q, status %q", h.bins(), h.git("status", "--porcelain"))
	}
}

// A name is a name everywhere, never a path: remove, update and the names inside a request are checked like add's.
// Without the check `remove ../../x` deletes ~/.agentenv/x.json.
func TestNamesThatArePathsAreRefused(t *testing.T) {
	h := initHost(t, "")
	h.ok("developer", "add", "jq")
	outside := h.home + "/x.json"
	os.WriteFile(outside, []byte(indexEntry("x", "")), 0o666)
	head, id := h.head(), h.contentsID()
	still := func(what string) {
		t.Helper()
		h.unchanged(what, head, id)
		if !isFile(outside) {
			t.Fatalf("%s deleted a file outside software/", what)
		}
	}
	h.run("developer", "remove", "jq", "../../x").wantFail(t, "agentenv: bad name: ../../x\n")
	still("remove")
	h.run("developer", "update", "../../x").wantFail(t, "agentenv: bad name: ../../x\n")
	still("update")

	h.run("developer", "approve", "../../x").wantFail(t, "agentenv: no pending request ../../x (see: agentenv status)\n") // an id is not a path either
	h.run("developer", "deny", "../../x").wantFail(t, "agentenv: no pending request ../../x (see: agentenv status)\n")
	still("approve and deny")

	// request files written by hand
	for _, fields := range [][]string{{"op", "remove", "names", "jq ../../x"}, {"op", "replace", "name", "../../x", "url", yq1, "patch", "no"}} {
		os.MkdirAll(h.decl+"/pending", 0o777)
		os.WriteFile(h.decl+"/pending/abc123.json", []byte(jsonLine(append([]string{"what", "x", "by", "agent", "at", "now"}, fields...)...)), 0o666)
		h.git("add", "-A")
		h.git("-c", "user.name=agent", "-c", "user.email=a@a", "commit", "-q", "-m", "odd request")
		head = h.head()
		h.run("developer", "approve", "abc123").wantFail(t, "agentenv: request abc123 holds a bad name: ../../x\nagentenv: request abc123 was not applied and is still waiting\n")
		still("approve " + fields[1])
		if len(h.pending()) != 1 || h.bins() != "jq" {
			t.Errorf("pending %v, commands %q", h.pending(), h.bins())
		}
		h.ok("developer", "deny", "abc123")
		head, id = h.head(), h.contentsID()
	}
}

func TestUpdate(t *testing.T) { // cmd_update, latest_rev
	h := initHost(t, "")
	h.ok("agent", "add", "jq", "ripgrep")
	h.ok("developer", "add", "yq", "--url", yq1)
	head, id := h.head(), h.contentsID()
	h.run("developer", "update").wantFail(t, "agentenv: usage: agentenv update <package>.. [--from <branch|version>]  |  agentenv update --all\n")
	h.run("developer", "update", "nosuch").wantFail(t, "agentenv: nosuch is not declared\n")
	h.run("developer", "update", "yq").wantFail(t, "agentenv: yq was installed from a download address: update it by adding it again with the new address\n")
	h.run("developer", "update", "jq", "--from", "nosuchbranch").wantFail(t, "agentenv: could not resolve the package index\n")
	h.run("developer", "update", "jq", "--from").wantFail(t, "agentenv: update: --from needs a value\n")
	h.unchanged("refused updates", head, id)

	h.nix.newest = revB // the index has moved on
	h.ok("developer", "update", "jq").wantOut(t, done("L1 update jq -> index bbbbbbb", "developer"))
	if h.entryText("jq") != indexEntry("jq", revB) || h.entryText("ripgrep") != indexEntry("ripgrep", "") {
		t.Error("only jq should have its own pin")
	}
	if r := h.ok("", "status"); !strings.Contains(r.out, "  jq  (package index, own pin bbbbbbb)\n  ripgrep  (package index)\n") {
		t.Errorf("status: %s", r.out)
	}
	h.ok("developer", "update", "ripgrep", "--from", revA).wantOut(t, done("L1 update ripgrep -> index aaaaaaa", "developer"))

	h.ok("developer", "update", "--all").wantOut(t, done("L1 update all", "developer")) // moves the environment pin, clears own pins
	lock, _ := os.ReadFile(h.decl + "/flake.lock")
	if h.entryText("jq") != indexEntry("jq", "") || h.entryText("ripgrep") != indexEntry("ripgrep", "") || !strings.Contains(string(lock), revB) || jvalue(h.entryText("yq"), "url") != yq1 {
		t.Error("update --all did not clear the own pins, move the environment pin and leave the url entry alone")
	}
	if r := h.ok("developer", "update", "--all"); r.out != "nothing to change\n" {
		t.Errorf("second update --all: %q", r.out)
	}
	h.nix.offline = true
	h.run("developer", "update", "--all").wantFail(t, "agentenv: could not fetch the package index\n")
}

// ---- undo

func TestUndo(t *testing.T) { // cmd_undo
	h := initHost(t, "open")
	h.ok("agent", "add", "jq")
	addJq := h.versionOf("L1 add jq")
	h.ok("developer", "add", "ripgrep")
	h.ok("agent", "add", "yq", "--url", yq1)
	addYq := h.versionOf("L1 add yq")
	withAll := h.contentsID()

	// the latest change
	h.ok("developer", "undo").wantOut(t, done("L1 undo [L1 add yq (url)] ("+addYq+")", "developer"))
	if h.bins() != "jq rg" {
		t.Errorf("commands: %s", h.bins())
	}
	// undo of an undo brings it back, exactly
	h.ok("agent", "undo")
	if h.bins() != "jq rg yq" || h.contentsID() != withAll {
		t.Errorf("commands: %s", h.bins())
	}
	// one earlier change; the later ones stay
	h.ok("developer", "undo", addJq).wantOut(t, done("L1 undo [L1 add jq] ("+addJq+")", "developer"))
	if h.bins() != "rg yq" {
		t.Errorf("commands: %s", h.bins())
	}
	// that change is gone already: nothing to do, no new version
	head, id := h.head(), h.contentsID()
	if r := h.ok("developer", "undo", addJq); r.out != "that change is no longer in effect (a later change already took it back); nothing to do\n" {
		t.Errorf("output %q", r.out)
	}
	h.unchanged("undo without effect", head, id)
	// refused: a later change touched the same entry
	h.ok("developer", "add", "yq", "--url", yq2)
	head, id = h.head(), h.contentsID()
	h.run("developer", "undo", addYq).wantFail(t, "agentenv: cannot undo "+addYq+" cleanly (a later change touched the same entry)\n")
	h.unchanged("refused undo", head, id)
	if r := h.run("developer", "undo", "nosuch"); r.code != 1 || !strings.HasSuffix(r.err, "agentenv: no such change: nosuch\n") {
		t.Errorf("exit %d: %s", r.code, r.err)
	}
	h.run("developer", "undo", h.versionOf("^init$")).wantFail(t, "agentenv: nothing to undo\n")
	h.unchanged("refused undos", head, id)
}

func TestUndoOnAFreshDeclaration(t *testing.T) {
	h := initHost(t, "")
	h.run("", "undo").wantFail(t, "agentenv: nothing to undo\n")
}

// ---- restore

func TestRestore(t *testing.T) { // cmd_restore, restore_effect, do_restore
	h := initHost(t, "open")
	h.ok("agent", "add", "jq")
	v1, id1 := h.head(), h.contentsID()
	h.ok("developer", "add", "ripgrep")
	h.ok("agent", "add", "yq", "--url", yq1)
	h.ok("agent", "remove", "jq")
	before, final := h.git("log", "--format=%H %an %s"), h.contentsID()

	h.run("agent", "restore").wantFail(t, "agentenv: usage: agentenv restore <version>   (versions are the ids shown by: agentenv history)\n")
	h.run("agent", "restore", "a", "b").wantFail(t, "agentenv: usage: agentenv restore <version>   (versions are the ids shown by: agentenv history)\n")
	h.run("agent", "restore", "nosuch").wantFail(t, "agentenv: no such version: nosuch (see the history for version ids)\n")
	if r := h.ok("agent", "restore", "HEAD"); r.out != "the software is already as it was at "+h.head()[:7]+"; nothing to do\n" {
		t.Errorf("restore HEAD: %q", r.out)
	}
	h.unchanged("restores that do nothing", strings.Fields(before)[0], final)

	h.ok("agent", "restore", v1[:10]).wantOut(t, done("L1 restore to "+v1[:7], "agent"))
	if h.contentsID() != id1 || h.bins() != "jq" {
		t.Errorf("the machine is not as it was at that version: %s", h.bins())
	}
	after := h.git("log", "--format=%H %an %s")
	if !strings.HasSuffix(after, "\n"+before) || strings.Count(after, "\n") != strings.Count(before, "\n")+1 { // one new entry, nothing erased
		t.Errorf("history was rewritten:\n%s", after)
	}
	if got, _ := os.ReadFile(h.decl + "/mode"); string(got) != "open\n" { // the mode is not software: it stays
		t.Errorf("mode: %q", got)
	}
	h.ok("developer", "undo") // taking the restore back gives the latest state again
	if h.contentsID() != final || h.bins() != "rg yq" {
		t.Errorf("commands: %s", h.bins())
	}
}

// A version that differs only in the pinned package index is restored too. The script compares software/ alone
// and answers "already as it was".
func TestRestoreToAVersionThatDiffersOnlyInThePin(t *testing.T) {
	h := initHost(t, "")
	h.ok("developer", "add", "jq")
	v, id := h.head(), h.contentsID()
	h.nix.newest = revB
	h.ok("developer", "update", "--all") // jq has no pin of its own: only flake.lock changes
	if h.contentsID() == id {
		t.Fatal("the update changed nothing")
	}
	r := h.ok("agent", "restore", v) // guarded: the request says what it would do
	if !strings.Contains(r.out, "\nIt would:\n  puts the package index back to its earlier version\nNothing has changed") {
		t.Errorf("request:\n%s", r.out)
	}
	h.ok("developer", "deny", h.pending()[0])
	h.ok("developer", "restore", v).wantOut(t, done("L1 restore to "+v[:7], "developer"))
	lock, _ := os.ReadFile(h.decl + "/flake.lock")
	if !strings.Contains(string(lock), revA) || h.contentsID() != id {
		t.Error("the package index pin was not put back")
	}
	if r := h.ok("developer", "restore", v); r.out != "the software is already as it was at "+v[:7]+"; nothing to do\n" {
		t.Errorf("restore again: %q", r.out)
	}
}

// Two entries with the same content (two programs from one archive) look like a rename to git; the effect must
// still name both. The script reports "puts alpha back to its earlier version" here.
func TestRestoreEffectDoesNotTakeTwoEntriesForARename(t *testing.T) {
	const tools = "https://example.org/tools.tgz"
	h := initHost(t, "")
	h.ok("developer", "add", "alpha", "--url", tools)
	v := h.head()
	h.ok("developer", "remove", "alpha")
	h.ok("developer", "add", "beta", "--url", tools)
	r := h.ok("agent", "restore", v)
	if !strings.Contains(r.out, "\nIt would:\n  brings back alpha\n  removes beta\nNothing has changed") {
		t.Errorf("request:\n%s", r.out)
	}
}

func TestRestoreKeepsModeAndRequests(t *testing.T) { // do_restore: only software/, the flake and the channel are put back
	h := initHost(t, "")
	h.ok("developer", "add", "jq")
	v := h.head()
	h.ok("developer", "add", "fd")
	h.ok("agent", "remove", "fd") // a request, made after v
	h.ok("developer", "restore", v)
	if len(h.pending()) != 1 || h.bins() != "jq" {
		t.Errorf("pending %v, commands %q", h.pending(), h.bins())
	}
}

// ---- modes and requests

func TestModeCommand(t *testing.T) { // mode, cmd_mode
	h := initHost(t, "")
	if r := h.ok("agent", "mode"); r.out != "guarded\n" { // no mode file yet: guarded
		t.Errorf("default mode: %q", r.out)
	}
	h.run("agent", "mode", "open").wantFail(t, "agentenv: only a person can change the mode\n")
	h.run("developer", "mode", "strict").wantFail(t, "agentenv: the strict mode (adds need approval too) is not built yet\n")
	h.run("developer", "mode", "bogus").wantFail(t, "agentenv: usage: agentenv mode [open|guarded]\n")
	h.ok("developer", "mode", "open").wantOut(t, done("L1 mode open", "developer"))
	if r := h.ok("developer", "mode", "open"); r.out != "nothing to change\n" {
		t.Errorf("same mode again: %q", r.out)
	}
	if r := h.ok("agent", "mode"); r.out != "open\n" {
		t.Errorf("mode: %q", r.out)
	}
	h.ok("", "mode", "guarded").wantOut(t, done("L1 mode guarded", "developer"))
}

// Who needs approval for what (needs_approval and its three callers): only the agent, only in guarded mode,
// and only for what takes software away or changes it. Adds and undo never wait.
func TestApprovalMatrix(t *testing.T) {
	for _, mode := range []string{"guarded", "open"} {
		for _, writer := range []string{"agent", "developer"} {
			h := initHost(t, mode)
			h.ok("developer", "add", "jq")
			v := h.head()
			h.ok("developer", "add", "yq", "--url", yq1)
			asks := writer == "agent" && mode == "guarded"
			for _, op := range [][]string{{"add", "fd"}, {"add", "fzf", "--url", fzf}, {"undo"}, {"add", "yq", "--url", yq2}, {"remove", "jq"}, {"restore", v}} {
				head, waiting := h.head(), len(h.pending())
				bins := h.bins()
				r := h.ok(writer, op...)
				wantRequest := asks && (op[0] == "remove" || op[0] == "restore" || strings.Join(op, " ") == "add yq --url "+yq2)
				isRequest := strings.HasPrefix(r.out, "NOT DONE YET. Request ")
				what := mode + "/" + writer + "/" + strings.Join(op, " ")
				if isRequest != wantRequest {
					t.Errorf("%s: request = %v, want %v\n%s", what, isRequest, wantRequest, r.out)
				}
				if isRequest && (h.bins() != bins || len(h.pending()) != waiting+1 || h.git("log", "-1", "--format=%an") != "agent") {
					t.Errorf("%s: a request must change no software and be recorded as one waiting request by the agent", what)
				}
				if !isRequest && (h.head() == head || len(h.pending()) != waiting || !strings.Contains(r.out, ", by "+writer+", ")) {
					t.Errorf("%s: not done directly: %s", what, r.out)
				}
			}
		}
	}
}

func TestRequestDenyAndApprove(t *testing.T) { // request, cmd_approve, cmd_deny, pending_file
	h := initHost(t, "")
	h.ok("developer", "add", "jq", "fd")
	h.ok("developer", "add", "yq", "--url", yq1)
	id := h.contentsID()

	// a request to remove
	r := h.ok("agent", "remove", "jq", "fd")
	req := h.pending()[0]
	if r.out != "NOT DONE YET. Request "+req+" is waiting for a person's approval: remove jq fd.\n"+
		"Nothing has changed on this machine. Tell the person; they approve with: agentenv approve "+req+"   (or refuse with: agentenv deny "+req+").\n"+
		"Do not get the same result another way while it is waiting.\n" {
		t.Errorf("output:\n%s", r.out)
	}
	file, _ := os.ReadFile(h.decl + "/pending/" + req + ".json")
	if !regexp.MustCompile(`^\{"op":"remove","what":"remove jq fd","by":"agent","at":"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ","names":"jq fd"\}\n$`).Match(file) || !regexp.MustCompile(`^[0-9a-f]{6}$`).MatchString(req) {
		t.Errorf("request %s: %s", req, file)
	}
	if h.git("log", "-1", "--format=%an: %s") != "agent: L1 request "+req+": remove jq fd" || h.contentsID() != id {
		t.Error("the request is not in the history, or the software changed")
	}
	if s := h.ok("", "status"); !regexp.MustCompile(`\nWAITING FOR APPROVAL: request ` + req + `: remove jq fd, asked by agent at \d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ\n`).MatchString(s.out) {
		t.Errorf("status: %s", s.out)
	}
	// who may decide
	h.run("agent", "approve", req).wantFail(t, "agentenv: agent asked for this, so agent cannot also approve it\n")
	h.run("agent", "deny", req).wantFail(t, "agentenv: agent asked for this, so agent cannot also decide it\n")
	h.run("developer", "approve").wantFail(t, "agentenv: usage: agentenv approve <request id>\n")
	h.run("developer", "deny").wantFail(t, "agentenv: usage: agentenv deny <request id>\n")
	h.run("developer", "approve", "nosuch").wantFail(t, "agentenv: no pending request nosuch (see: agentenv status)\n")
	h.run("developer", "deny", "nosuch").wantFail(t, "agentenv: no pending request nosuch (see: agentenv status)\n")
	if len(h.pending()) != 1 {
		t.Fatal("the request is gone")
	}
	// denied: recorded, nothing applied
	h.ok("developer", "deny", req).wantOut(t, done("L1 denied request "+req+": remove jq fd (asked by agent, denied by developer)", "developer"))
	if len(h.pending()) != 0 || h.contentsID() != id || h.bins() != "fd jq yq" {
		t.Error("a denied request must leave the software alone and stop waiting")
	}
	h.run("developer", "deny", req).wantFail(t, "agentenv: no pending request "+req+" (see: agentenv status)\n")

	// approved: remove
	h.ok("agent", "remove", "jq")
	req = h.pending()[0]
	h.ok("developer", "approve", req).wantOut(t, done("L1 remove jq (request "+req+" by agent, approved by developer)", "developer"))
	if h.bins() != "fd yq" || len(h.pending()) != 0 {
		t.Errorf("commands: %s", h.bins())
	}
	v := h.head()

	// approved: replace
	h.run("agent", "add", "yq", "--url", "https://localhost/yq").wantFail(t, "agentenv: localhost only exists on this machine or network, so another machine could not rebuild from it. Give the original public download address (for example the release file on the project's site), not a local copy.\n")
	r = h.ok("agent", "add", "yq", "--url", yq2, "--patch")
	req = h.pending()[0]
	if !strings.HasPrefix(r.out, "NOT DONE YET. Request "+req+" is waiting for a person's approval: replace yq with the file at "+yq2+".\nNothing has changed") || jvalue(h.entryText("yq"), "url") != yq1 {
		t.Errorf("output:\n%s", r.out)
	}
	file, _ = os.ReadFile(h.decl + "/pending/" + req + ".json")
	if !strings.HasSuffix(string(file), `,"name":"yq","url":"`+yq2+`","patch":"yes"}`+"\n") {
		t.Errorf("request: %s", file)
	}
	h.ok("developer", "approve", req).wantOut(t, done("L1 replace yq with the file at "+yq2+" (request "+req+" by agent, approved by developer)", "developer"))
	if jvalue(h.entryText("yq"), "url") != yq2 || jvalue(h.entryText("yq"), "patch") != "yes" {
		t.Errorf("entry: %s", h.entryText("yq"))
	}

	// approved: restore, with what it would do
	h.ok("developer", "add", "tree")
	h.ok("developer", "remove", "fd")
	r = h.ok("agent", "restore", v)
	req = h.pending()[0]
	if r.out != "NOT DONE YET. Request "+req+" is waiting for a person's approval: restore to "+v[:7]+".\nIt would:\n"+
		"  brings back fd\n  removes tree\n  puts yq back to its earlier version\n"+
		"Nothing has changed on this machine. Tell the person; they approve with: agentenv approve "+req+"   (or refuse with: agentenv deny "+req+").\n"+
		"Do not get the same result another way while it is waiting.\n" {
		t.Errorf("output:\n%s", r.out)
	}
	h.ok("developer", "approve", req).wantOut(t, done("L1 restore to "+v[:7]+" (request "+req+" by agent, approved by developer)", "developer"))
	if h.bins() != "fd yq" || jvalue(h.entryText("yq"), "url") != yq1 || len(h.pending()) != 0 {
		t.Errorf("commands %q, yq %s", h.bins(), h.entryText("yq"))
	}

	// a request file this version does not understand
	os.MkdirAll(h.decl+"/pending", 0o777)
	os.WriteFile(h.decl+"/pending/abc123.json", []byte(`{"op":"explode","what":"x","by":"agent","at":"now"}`+"\n"), 0o666)
	h.git("add", "-A")
	h.git("-c", "user.name=agent", "-c", "user.email=a@a", "commit", "-q", "-m", "odd request")
	head := h.head()
	h.run("developer", "approve", "abc123").wantFail(t, "agentenv: request abc123 has an unknown operation: explode\nagentenv: request abc123 was not applied and is still waiting\n")
	if len(h.pending()) != 1 {
		t.Error("the request is gone")
	}
	h.unchanged("unknown operation", head, h.contentsID())
}

// An approval that cannot be carried out leaves the request waiting and the declaration clean, and says so.
// The script deletes the request file first: after a failed download that deletion stays in the working tree.
func TestFailedApprovalKeepsTheRequest(t *testing.T) {
	h := initHost(t, "")
	h.ok("developer", "add", "jq", "fd")
	h.ok("developer", "add", "yq", "--url", yq1)
	waits := func(req string) string { return "agentenv: request " + req + " was not applied and is still waiting\n" }

	h.ok("agent", "add", "yq", "--url", yq2) // replace, and then the file disappears from the site
	delete(h.nix.downloads, yq2)
	req, head, id := h.pending()[0], h.head(), h.contentsID()
	h.run("developer", "approve", req).wantFail(t, "agentenv: could not download "+yq2+"\n"+waits(req))
	h.unchanged("approve with a failed download", head, id)
	if len(h.pending()) != 1 || jvalue(h.entryText("yq"), "url") != yq1 {
		t.Errorf("pending %v, yq %s", h.pending(), h.entryText("yq"))
	}
	h.ok("developer", "deny", req)

	h.ok("agent", "remove", "fd") // remove, and then the rest does not build
	h.nix.broken["jq"] = true
	req, head, id = h.pending()[0], h.head(), h.contentsID()
	r := h.run("developer", "approve", req)
	if r.code != 1 || !strings.HasSuffix(r.err, unchangedMsg+waits(req)) {
		t.Errorf("exit %d: %s", r.code, r.err)
	}
	h.unchanged("approve with a failed build", head, id)
	if len(h.pending()) != 1 || h.bins() != "fd jq yq" {
		t.Errorf("pending %v, commands %q", h.pending(), h.bins())
	}
	h.nix.broken["jq"] = false
	h.ok("developer", "approve", req) // once it builds again the same request goes through
	if len(h.pending()) != 0 || h.bins() != "jq yq" {
		t.Errorf("pending %v, commands %q", h.pending(), h.bins())
	}
}

// ---- status, history, search, push, sync

func TestStatus(t *testing.T) { // cmd_status, path_exes
	h := newHost(t)
	os.WriteFile(h.path+"/there-before", nil, 0o755)
	h.ok("", "init")
	h.ok("agent", "add", "ripgrep", "jq")
	h.ok("agent", "add", "yq", "--url", yq1)
	want := "mode: guarded\ndeclared (3):\n  jq  (package index)\n  ripgrep  (package index)\n  yq  (from " + yq1 + ")\n" +
		"environment: built from " + h.head()[:7] + " (up to date), contents id " + h.contentsID()[:12] + "\n" +
		"backup: no remote configured (changes survive a restart, not a lost disk)\n" +
		"undeclared executables on PATH: none\n"
	if r := h.ok("", "status"); r.out != want || r.err != "" {
		t.Errorf("status:\n%s\nwant:\n%s", r.out, want)
	}
	// drift: programs that appeared on PATH without this tool; other files and the profile itself do not count
	os.WriteFile(h.path+"/rogue", nil, 0o755)
	os.WriteFile(h.path+"/another", nil, 0o700)
	os.WriteFile(h.path+"/data.txt", nil, 0o644)
	os.Mkdir(h.path+"/dir", 0o755)
	t.Setenv("PATH", h.path+":"+h.home+"/profile/bin::/nonexistent")
	if r := h.ok("", "status"); !strings.HasSuffix(r.out, "undeclared executables on PATH (2):\n  "+h.path+"/another\n  "+h.path+"/rogue\n") {
		t.Errorf("status:\n%s", r.out)
	}
	// an entry made for another kind of machine
	other := strings.Replace(h.entryText("yq"), thisSystem(), "riscv64-linux", 1)
	os.WriteFile(h.decl+"/software/yq.json", []byte(other), 0o666)
	if r := h.ok("", "status"); !strings.Contains(r.out, "  yq  (from "+yq1+" — for riscv64-linux, NOT AVAILABLE on this system)\n") {
		t.Errorf("status:\n%s", r.out)
	}
}

// Without the baseline file status still answers: the baseline counts as empty, and one line says so.
// The script stops here (`comm` fails under set -e) after printing the first half.
func TestStatusWithoutABaseline(t *testing.T) {
	h := initHost(t, "")
	os.WriteFile(h.path+"/one", nil, 0o755)
	os.WriteFile(h.path+"/two", nil, 0o755)
	os.Remove(h.home + "/baseline")
	r := h.ok("", "status")
	if !strings.HasSuffix(r.out, "\nundeclared executables on PATH: 2 (no baseline was recorded on this machine, so every program on PATH counts; not listed)\n") || r.err != "" {
		t.Errorf("status:\n%s%s", r.out, r.err)
	}
}

func TestBackupStatusPushAndSync(t *testing.T) { // push_once, push_bg, cmd_push, cmd_sync, the backup line of cmd_status
	a := initHost(t, "")
	a.run("", "push").wantFail(t, "agentenv: push failed\n") // no remote
	if r := a.run("", "sync"); r.code == 0 || r.out != "" {
		t.Errorf("sync without a remote: exit %d %q", r.code, r.out)
	}
	remote := a.home + "-remote.git"
	system(os.Stderr, a.nix.git, "init", "-q", "--bare", "-b", "main", remote)
	a.git("remote", "add", "origin", remote)
	backup := func(h *host) string {
		out := h.ok("", "status").out
		i := strings.Index(out, "backup: ")
		return out[i : i+strings.Index(out[i:], "\n")]
	}
	if got := backup(a); got != "backup: all change(s) NOT YET PUSHED" {
		t.Error(got)
	}
	if r := a.ok("", "push"); r.out != "pushed "+a.head()[:7]+"\n" {
		t.Errorf("push: %q", r.out)
	}
	if got := backup(a); got != "backup: pushed" {
		t.Error(got)
	}
	startPush = func() {} // the background push has not happened yet
	a.ok("agent", "add", "jq")
	if got := backup(a); got != "backup: 1 change(s) NOT YET PUSHED" {
		t.Error(got)
	}
	startPush = func() { pushOnce() }
	a.ok("agent", "add", "fd") // every transaction pushes
	if got, _ := system(os.Stderr, a.nix.git, "-C", remote, "rev-parse", "main"); got != a.head() || backup(a) != "backup: pushed" {
		t.Error("the transaction did not push")
	}
	// a second machine follows the first
	b := a.other("b")
	b.ok("", "init", "--from", remote)
	a.ok("developer", "add", "ripgrep")
	b.ok("", "sync").wantOut(t, regexp.MustCompile(`^applied `+a.head()[:7]+`  \[3 entries, \d+ ms\]\n$`))
	if b.bins() != "fd jq rg" || b.contentsID() != a.contentsID() {
		t.Errorf("commands: %s", b.bins())
	}
}

func TestHistory(t *testing.T) { // cmd_history
	h := initHost(t, "")
	h.ok("agent", "add", "jq")
	want := regexp.MustCompile(`^[0-9a-f]{7}  \d{4}-\d\d-\d\d \d\d:\d\d:\d\d  agent       L1 add jq\n[0-9a-f]{7}  \d{4}-\d\d-\d\d \d\d:\d\d:\d\d  developer   init\n$`)
	if r := h.ok("", "history"); !want.MatchString(r.out) {
		t.Errorf("history:\n%s", r.out)
	}
}

func TestSearch(t *testing.T) { // cmd_search, lookup
	h := initHost(t, "")
	h.run("", "search").wantFail(t, "agentenv: usage: agentenv search <package or command name>...\n")
	for want, words := range map[string][]string{
		"jq:\n  jq  (package jq-1.0)\ninstall with: add <package name>\n":                                                                                                               {"jq"},
		"pdftotext:\n  poppler-utils  (package poppler-utils-1.0, provides the command pdftotext)\ninstall with: add <package name>\n":                                                  {"pdftotext"},
		"rg:\n  ripgrep  (package ripgrep-1.0, provides the command rg)\nfd:\n  fd  (package fd-1.0)\ninstall with: add <package name>\n":                                               {"rg", "nosuchthing", "bad!word", "fd"},
		"Nothing in the index is named like that, as a package or as a command.\nSearch for the command you want to run (for example 7z, pdftotext, convert), not for a description.\n": {"nosuchthing", "bad!word"},
	} {
		if r := h.ok("agent", append([]string{"search"}, words...)...); r.out != want || r.err != "" {
			t.Errorf("search %v:\n%s", words, r.out)
		}
	}
}

func TestLookupWithoutAPin(t *testing.T) { // pinned_ref: no pin in flake.lock, so no name is known
	h := initHost(t, "")
	os.WriteFile(h.decl+"/flake.lock", []byte("{}\n"), 0o666)
	r := h.ok("", "search", "jq")
	if !strings.HasPrefix(r.out, "Nothing in the index") || !strings.Contains(r.err, "agentenv: no package index pin found\n") {
		t.Errorf("%q %q", r.out, r.err)
	}
}

// A declaration written by the bash version (same files, same bytes) is read by this version.
func TestReadsADeclarationMadeByTheScript(t *testing.T) {
	h := initHost(t, "")
	os.WriteFile(h.decl+"/software/jq.json", []byte(`{"kind":"nixpkgs","attr":"jq","rev":"`+revB+`"}`+"\n"), 0o666)
	os.WriteFile(h.decl+"/software/yq.json", []byte(`{"kind":"url","url":"`+yq1+`","hash":"sha256-x=","system":"`+thisSystem()+`","patch":"no"}`+"\n"), 0o666)
	os.WriteFile(h.decl+"/mode", []byte("open\n"), 0o666)
	h.git("add", "-A")
	h.git("-c", "user.name=agent", "-c", "user.email=agent@agentenv", "commit", "-q", "-m", "L1 add jq")
	h.ok("", "apply")
	r := h.ok("", "status")
	if !strings.HasPrefix(r.out, "mode: open\ndeclared (2):\n  jq  (package index, own pin bbbbbbb)\n  yq  (from "+yq1+")\nenvironment: built from ") || h.bins() != "jq yq" {
		t.Errorf("status:\n%s", r.out)
	}
	h.ok("agent", "remove", "jq").wantOut(t, done("L1 remove jq", "agent")) // open mode, read from the file
}
