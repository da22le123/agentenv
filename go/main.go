// agentenv: one declaration of an agent's software (L1), kept in git, applied with Nix.
// Every write is one transaction: edit -> build -> commit -> switch -> push (background).
//
// Declaration repo:  flake.nix (fixed) + flake.lock (environment pin) + software/<name>.json (one per entry)
// Entry kinds:       nixpkgs  package from the Nix package index (optionally pinned on its own)
//
//	url      ready-built binary or archive at a public download address, pinned by hash
//
// Deliberately not handled: libraries, source repositories, anything that must be built. Those belong in the project.
//
// This is a port of the bash script ../agentenv; that script is the specification.
package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"
)

var (
	t0          int64
	homeDir     string
	decl        string // git repo holding the declaration
	profile     string // Nix profile; profile/bin goes on the agent's PATH
	baseline    string // executables that were on PATH when this host was set up
	applied     string // declaration version the environment was last built from
	writer      string
	needCommand bool // set by add: an entry that brings no new command is refused instead of silently "succeeding"
	failNames   []string
)

func setup() { // read the environment; called once per run
	t0 = now()
	homeDir = envOr("AGENTENV_HOME", os.Getenv("HOME")+"/.agentenv")
	decl, profile, baseline, applied = homeDir+"/decl", homeDir+"/profile", homeDir+"/baseline", homeDir+"/applied"
	writer = envOr("AGENTENV_WRITER", "developer")
	needCommand, failNames = false, nil
	os.Setenv("NIX_CONFIG", "extra-experimental-features = nix-command flakes")
}

const sw = "software"

const usage = `usage: agentenv init [--from <repo> [--rev <version>]]
       agentenv add <package>..                                  from the Nix package index
       agentenv add <name> --url <public download address>      ready-built binary or archive, pinned by hash
       agentenv remove <name>..
       agentenv update <package>.. [--from <branch>] | update --all
       agentenv undo [<change>]                                  take back one change, keep the others
       agentenv restore <version>                                put the software back as it was at that version
       agentenv mode [open|guarded]                              guarded (default): the agent's remove, replace and restore need a person's approval
       agentenv approve <id> | deny <id>                          decide a request that is waiting
       agentenv search <words>                                   find a package name in the index
       agentenv status | history | apply | push | sync
writer: AGENTENV_WRITER=agent|developer (default developer)
`

func main() { os.Exit(agentenv(os.Args[1:])) }

type exit int // how a command stops early: exit code, carried by panic up to agentenv()

// agentenv runs one command line and returns the exit code.
func agentenv(args []string) (code int) {
	defer func() {
		if r := recover(); r != nil {
			e, isExit := r.(exit)
			if !isExit {
				panic(r)
			}
			code = int(e)
		}
	}()
	setup()
	c := "help"
	if len(args) > 0 {
		c, args = args[0], args[1:]
	}
	commands := map[string]func([]string){
		"init": cmdInit, "apply": cmdApply, "add": cmdAdd, "remove": cmdRemove, "update": cmdUpdate, "undo": cmdUndo,
		"restore": cmdRestore, "approve": cmdApprove, "deny": cmdDeny, "mode": cmdMode, "history": cmdHistory,
		"status": cmdStatus, "search": cmdSearch, "push": cmdPush, "sync": cmdSync,
		"__push": func([]string) { pushOnce() }, // internal: the background push started by a transaction
	}
	if f, ok := commands[c]; ok {
		if strings.Contains(" apply add remove update undo restore approve deny mode sync ", " "+c+" ") {
			defer lock()() // init takes it itself, once its directory exists
		}
		f(args)
	} else {
		fmt.Print(usage)
	}
	return 0
}

// ---- small helpers

func die(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "agentenv: "+format+"\n", a...)
	panic(exit(1))
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func now() int64 { return time.Now().UnixMilli() }

func first(s string, n int) string { // the first n characters, like ${s:0:n}
	if len(s) > n {
		return s[:n]
	}
	return s
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

func isFile(path string) bool { st, err := os.Stat(path); return err == nil && st.Mode().IsRegular() }

func write(path, content string) {
	if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
		die("%v", err)
	}
}

// command runs a program and returns its standard output without trailing newlines (like $(...)) and its exit code.
// Every call to nix, git, tar and unzip goes through this variable, so the tests can put a fake Nix in its place.
var command = system

func system(stderr io.Writer, name string, args ...string) (string, int) {
	var out bytes.Buffer
	c := exec.Command(name, args...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, &out, stderr
	code := 0
	if err := c.Run(); err != nil {
		code = 127
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else if stderr != nil { // the program could not be started at all
			fmt.Fprintf(os.Stderr, "agentenv: %v\n", err)
		}
	}
	return strings.TrimRight(out.String(), "\n"), code
}

func run(name string, args ...string) (string, int)   { return command(os.Stderr, name, args...) } // errors shown
func quiet(name string, args ...string) (string, int) { return command(nil, name, args...) }       // errors hidden
func g(args ...string) (string, int)                  { return run("git", append([]string{"-C", decl}, args...)...) }
func gq(args ...string) (string, int)                 { return quiet("git", append([]string{"-C", decl}, args...)...) }

// must stops the program when a step that has to work did not (the script does the same through `set -e`).
func must(out string, code int) string {
	if code != 0 {
		panic(exit(code))
	}
	return out
}

func ok(_ string, code int) bool { return code == 0 }

// lock makes this the only command that changes the declaration or the environment: a second one waits here until
// the first is done, then works on what the first left. Commands that only read (status, history, search) take no lock.
// On a machine that is not initialised there is nothing to lock.
func lock() (unlock func()) {
	f, err := os.OpenFile(homeDir+"/lock", os.O_CREATE|os.O_RDWR, 0o666)
	if err != nil {
		return func() {}
	}
	for syscall.Flock(int(f.Fd()), syscall.LOCK_EX) == syscall.EINTR {
	}
	return func() { f.Close() }
}

func needInit() {
	if !exists(decl + "/.git") {
		die("not initialised; run: agentenv init")
	}
}

// ---- entries

func entry(name string) string { return decl + "/" + sw + "/" + name + ".json" }

func isDeclared(name string) bool { return isFile(entry(name)) }

func declared() []string { // names of all entries, sorted
	var names []string
	files, _ := os.ReadDir(decl + "/" + sw)
	for _, f := range files {
		n := f.Name()
		if strings.HasSuffix(n, ".json") && !strings.HasPrefix(n, ".") && isFile(decl+"/"+sw+"/"+n) {
			names = append(names, strings.TrimSuffix(n, ".json"))
		}
	}
	return names
}

// jget reads one string value from a JSON file written by this tool (entries and requests are flat objects of strings).
func jget(path, key string) string {
	j, _ := os.ReadFile(path)
	return jvalue(string(j), key)
}

func jvalue(j, key string) string {
	var object map[string]any
	if json.Unmarshal([]byte(j), &object) == nil {
		v, _ := object[key].(string)
		return v
	}
	// not JSON as a whole: read it the way the script does
	if m := regexp.MustCompile(`"` + regexp.QuoteMeta(key) + `":"([^"]*)"`).FindStringSubmatch(j); m != nil {
		return m[1]
	}
	return ""
}

// jsonLine writes keys and values as one JSON object on one line, in the given order and without spaces: for ordinary
// values exactly what the script's printf writes, and still valid JSON when a value holds a quote or a backslash.
func jsonLine(keysAndValues ...string) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false) // keep & < > as they are
	for i, s := range keysAndValues {
		b.WriteString([]string{",", ":"}[i%2])
		enc.Encode(s)
	}
	return "{" + strings.ReplaceAll(b.String(), "\n", "")[1:] + "}\n"
}

func field(name, key string) string { return jget(entry(name), key) }

func indexEntry(attr, rev string) string {
	return jsonLine("kind", "nixpkgs", "attr", attr, "rev", rev)
}

func urlEntry(url, hash, system, patch string) string {
	return jsonLine("kind", "url", "url", url, "hash", hash, "system", system, "patch", patch)
}

func writeIndex(name, rev string) { write(entry(name), indexEntry(name, rev)) }

func thisSystem() string {
	a := map[string]string{"arm64": "aarch64", "amd64": "x86_64"}[runtime.GOARCH]
	if a == "" {
		a = runtime.GOARCH
	}
	if runtime.GOOS == "darwin" {
		return a + "-darwin"
	}
	return a + "-linux"
}

func pathExes() []string { // every executable file on PATH outside the profile, sorted
	seen := map[string]bool{}
	for _, d := range strings.Split(os.Getenv("PATH"), ":") {
		if d == "" || d == profile+"/bin" {
			continue
		}
		files, _ := os.ReadDir(d)
		for _, f := range files {
			p := d + "/" + f.Name()
			if !strings.HasPrefix(f.Name(), ".") && isFile(p) && syscall.Access(p, 1) == nil {
				seen[p] = true
			}
		}
	}
	var all []string
	for p := range seen {
		all = append(all, p)
	}
	sort.Strings(all)
	return all
}

// ---- the transaction

var dirtyTree = regexp.MustCompile(`Git tree .* is dirty`)

// build builds the declaration as it is on disk and activates nothing. It returns the store path, or the last lines of the log.
func build() (out, log string, ok bool) {
	var errs bytes.Buffer
	out, code := command(&errs, "nix", "build", "--no-link", "--print-out-paths", decl+"#default")
	if code == 0 {
		return out, "", true
	}
	var keep []string
	for _, l := range strings.Split(strings.TrimSuffix(errs.String(), "\n"), "\n") {
		if l != "" && !dirtyTree.MatchString(l) && !strings.Contains(l, "stack trace truncated") {
			keep = append(keep, l+"\n")
		}
	}
	if len(keep) > 6 {
		keep = keep[len(keep)-6:]
	}
	return "", strings.Join(keep, ""), false
}

func switchTo(out string) {
	must(run("nix-env", "--profile", profile, "--set", out))
	write(applied, must(g("rev-parse", "HEAD"))+"\n")
}

func hasRemote() bool { return ok(gq("remote", "get-url", "origin")) }

var retryWait = time.Second // between attempts to push

func pushOnce() bool {
	for i := 0; i < 5; i++ {
		if ok(gq("push", "-q", "-u", "origin", "HEAD:main")) {
			return true
		}
		time.Sleep(retryWait)
	}
	return false
}

// pushBackground starts the push in a separate process and does not wait for it. Like the script's background job,
// it keeps this program's output open, so a caller that captures the output still waits until the push has ended.
func pushBackground() {
	if hasRemote() {
		startPush()
	}
}

var startPush = func() {
	if self, err := os.Executable(); err == nil {
		c := exec.Command(self, "__push")
		c.Stdout, c.Stderr = os.Stdout, os.Stderr
		c.Start()
	}
}

func names(dir string) map[string]bool { // what `ls dir` lists
	set := map[string]bool{}
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		if !strings.HasPrefix(f.Name(), ".") {
			set[f.Name()] = true
		}
	}
	return set
}

// commit makes the edited declaration real: build, commit, switch, push. It returns the line that reports the change.
func commit(msg string) string {
	must(g("add", "-A")) // Nix only sees files git knows about
	if ok(g("diff", "--cached", "--quiet")) {
		return "nothing to change"
	}
	out, log, built := build()
	if !built {
		must(g("reset", "-q", "--hard", "HEAD"))
		unknown := false
		for _, n := range failNames {
			if pkgVersion(n) == "" {
				suggest(n)
				unknown = true
			}
		}
		if !unknown { // the build log only helps when the name itself was fine
			fmt.Fprint(os.Stderr, log)
		}
		die("nothing was installed and the declaration is unchanged")
	}
	if needCommand {
		have, brings := names(profile+"/bin"), false
		for n := range names(out + "/bin") {
			brings = brings || !have[n]
		}
		if !brings {
			must(g("reset", "-q", "--hard", "HEAD"))
			die("this adds no command-line program, so nothing was installed. Libraries (Python, Node and similar packages) are not supported here: add the runtime (python3, nodejs) with this tool and install libraries into the project's own environment (python3 -m venv, npm install).")
		}
	}
	must(g("-c", "user.name="+writer, "-c", "user.email="+writer+"@agentenv", "commit", "-q", "-m", msg))
	switchTo(out)
	pushBackground()
	short, _ := g("rev-parse", "--short", "HEAD")
	return fmt.Sprintf("%s  [%s, by %s, %d ms]", msg, short, writer, now()-t0)
}

func transact(msg string) { fmt.Println(commit(msg)) }

// ---- init, apply

//go:embed flake.nix.tmpl
var flakeTemplate string

func optValue(cmd string, args []string) string { // the value after an option such as --url
	if len(args) < 2 {
		die("%s: %s needs a value", cmd, args[0])
	}
	return args[1]
}

func cmdInit(args []string) {
	from, rev := "", ""
	for len(args) > 0 {
		switch args[0] {
		case "--from":
			from, args = optValue("init", args), args[2:]
		case "--rev":
			rev, args = optValue("init", args), args[2:]
		default:
			die("init: unknown option %s", args[0])
		}
	}
	if err := os.MkdirAll(homeDir, 0o777); err != nil {
		die("%v", err)
	}
	defer lock()()
	if exists(decl) {
		die("already initialised at %s", decl)
	}
	exes := ""
	for _, p := range pathExes() {
		exes += p + "\n"
	}
	write(baseline, exes)
	write(homeDir+"/indexdb", envOr("AGENTENV_INDEX_DB", "github:nix-community/nix-index-database")+"\n")
	if from != "" {
		must(run("git", "clone", "-q", from, decl))
		if rev != "" {
			must(g("reset", "-q", "--hard", rev))
		}
	} else {
		must(run("git", "init", "-q", "-b", "main", decl))
		channel := envOr("AGENTENV_NIXPKGS", "nixpkgs-unstable")
		write(decl+"/flake.nix", strings.Replace(flakeTemplate, "@CHANNEL@", channel, 1))
		write(decl+"/channel", channel+"\n")
		if err := os.Mkdir(decl+"/"+sw, 0o777); err != nil {
			die("%v", err)
		}
		write(decl+"/"+sw+"/.keep", "")
		must(g("add", "-A"))
		if !ok(quiet("nix", "flake", "lock", decl)) { // leave nothing half-made, so init can be run again
			os.RemoveAll(decl)
			os.Remove(baseline)
			os.Remove(homeDir + "/indexdb")
			os.Remove(homeDir + "/lock")
			os.Remove(homeDir) // only goes when it is empty
			die("could not fetch the package index %s; nothing was initialised", channel)
		}
		must(g("add", "-A"))
		must(g("-c", "user.name="+writer, "-c", "user.email="+writer+"@agentenv", "commit", "-q", "-m", "init"))
	}
	cmdApply(nil)
	fmt.Printf("put this on the agent's PATH: %s/bin\n", profile)
}

func cmdApply([]string) { // make the Nix environment equal to the declaration at HEAD
	needInit()
	out, log, built := build()
	if !built {
		fmt.Fprint(os.Stderr, log)
		die("build failed")
	}
	switchTo(out)
	short, _ := g("rev-parse", "--short", "HEAD")
	fmt.Printf("applied %s  [%d entries, %d ms]\n", short, len(declared()), now()-t0)
}

// ---- add, remove, update, undo

var goodName = regexp.MustCompile(`^[A-Za-z0-9._+-]+$`)

// checkURL accepts only public https addresses: anything else could not be rebuilt on another machine.
func checkURL(url string) {
	if msg := urlProblem(url); msg != "" {
		die("%s", msg)
	}
}

var localHost = regexp.MustCompile(`^(localhost|.*\.local|.*\.internal|127\..*|10\..*|192\.168\..*|169\.254\..*|172\.1[6-9]\..*|172\.2[0-9]\..*|172\.3[01]\..*|0\.0\.0\.0)$`)

func urlProblem(address string) string {
	u, err := url.Parse(address)
	if !strings.HasPrefix(address, "https://") || err != nil || u.Hostname() == "" {
		return "give a public https download address (got: " + address + ")"
	}
	if u.User != nil { // "https://github.com@localhost/x" goes to localhost
		return "give a public https download address without a user name in it (got: " + address + ")"
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if localHost.MatchString(host) || strings.Contains(host, ":") { // a name or range that is never public, or an IPv6 address
		return host + " only exists on this machine or network, so another machine could not rebuild from it. Give the original public download address (for example the release file on the project's site), not a local copy."
	}
	return ""
}

// programsIn looks through an archive's file list for a file called name; if there is none it returns the files that look like programs.
func programsIn(files, name string) (found bool, others string) {
	for _, f := range strings.Split(files, "\n") {
		if strings.HasSuffix(f, "/") {
			continue
		}
		b := f[strings.LastIndex(f, "/")+1:]
		if b == name {
			return true, ""
		}
		skip := strings.Contains(b, ".") || b == "Makefile"
		for _, p := range []string{"LICENSE", "COPYING", "README", "UNLICENSE", "CHANGELOG", "NOTICE"} {
			skip = skip || strings.HasPrefix(b, p)
		}
		if !skip {
			others += " " + b
		}
	}
	return false, others
}

func hasSuffix(s string, suffixes ...string) bool {
	for _, x := range suffixes {
		if strings.HasSuffix(s, x) {
			return true
		}
	}
	return false
}

func addURL(name, url, patch string) {
	checkURL(url)
	j, code := quiet("nix", "store", "prefetch-file", "--json", url)
	if code != 0 {
		die("could not download %s", url)
	}
	hash, store := jvalue(j, "hash"), jvalue(j, "storePath")
	if hash == "" {
		die("could not hash %s", url)
	}
	files := ""
	if hasSuffix(url, ".tar.gz", ".tgz", ".tar.xz", ".tar.bz2") {
		files, _ = quiet("tar", "-tf", store)
	} else if hasSuffix(url, ".zip") {
		files, _ = quiet("unzip", "-Z1", store)
	}
	if files != "" {
		if found, others := programsIn(files, name); !found {
			if others == "" {
				others = " (none recognised)"
			}
			die("the archive has no file called '%s', so there is nothing to install under that name. Programs in it:%s. Call again with one of those as the name.", name, others)
		}
	}
	write(entry(name), urlEntry(url, hash, thisSystem(), patch))
}

func once(list []string) []string { // the list without repeats, in the same order
	var out []string
	for _, x := range list {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

func cmdAdd(args []string) {
	needInit()
	needCommand = true
	url, patch, verb := "", "no", "add"
	var pkgs []string
	for len(args) > 0 {
		switch a := args[0]; {
		case a == "--url":
			url, args = optValue("add", args), args[2:]
		case a == "--patch":
			patch, args = "yes", args[1:]
		case a == "--git" || a == "--rev" || a == "--scripts":
			die("installing from a git repository is not supported: use the project's release file with --url, or clone the repository into your workspace")
		case strings.HasPrefix(a, "-"):
			die("add: unknown option %s", a)
		default:
			pkgs, args = append(pkgs, a), args[1:]
		}
	}
	pkgs = once(pkgs)
	if len(pkgs) == 0 {
		die("usage: agentenv add <package>..  |  add <name> --url <public download address> [--patch]")
	}
	for _, p := range pkgs {
		if !goodName.MatchString(p) {
			die("bad name: %s", p)
		}
	}
	if url != "" {
		if len(pkgs) != 1 {
			die("give exactly one name with --url")
		}
		p := pkgs[0]
		if isDeclared(p) {
			verb = "replace"
			if field(p, "url") == url {
				fmt.Printf("%s is already installed from exactly this address; nothing to do.\n", p)
				return
			}
			if needsApproval() {
				checkURL(url)
				request("replace", "replace "+p+" with the file at "+url, "", "name", p, "url", url, "patch", patch)
				return
			}
			needCommand = false // a replacement brings the same command again, not a new one
		}
		addURL(p, url, patch)
		transact("L1 " + verb + " " + p + " (url)")
		return
	}
	var fresh []string
	for _, p := range pkgs {
		if isDeclared(p) {
			fmt.Printf("%s is already installed; nothing to do.\n", p)
		} else {
			fresh = append(fresh, p)
		}
	}
	if len(fresh) == 0 {
		return
	}
	for _, p := range fresh {
		writeIndex(p, "")
	}
	failNames = fresh
	transact("L1 add " + strings.Join(fresh, " "))
}

func cmdRemove(args []string) {
	needInit()
	args = once(args)
	if len(args) == 0 {
		die("usage: agentenv remove <name>...")
	}
	for _, p := range args {
		if !goodName.MatchString(p) {
			die("bad name: %s", p)
		}
		if !isDeclared(p) {
			die("%s is not declared", p)
		}
	}
	all := strings.Join(args, " ")
	if needsApproval() {
		request("remove", "remove "+all, "", "names", all)
		return
	}
	for _, p := range args {
		if err := os.Remove(entry(p)); err != nil {
			die("%v", err)
		}
	}
	transact("L1 remove " + all)
}

var revision = regexp.MustCompile(`"revision":"([0-9a-f]{40})"`)

func latestRev(ref string) string { // newest version of the package index on a branch (or the version itself)
	j, code := quiet("nix", "flake", "metadata", "--refresh", "--json", "github:NixOS/nixpkgs/"+ref)
	if m := revision.FindStringSubmatch(j); code == 0 && m != nil {
		return m[1]
	}
	return ""
}

func cmdUpdate(args []string) { // update named index packages only (pin them to a newer index), or everything with --all
	needInit()
	from, all := "", false
	var pkgs []string
	for len(args) > 0 {
		switch args[0] {
		case "--from":
			from, args = optValue("update", args), args[2:]
		case "--all":
			all, args = true, args[1:]
		default:
			pkgs, args = append(pkgs, args[0]), args[1:]
		}
	}
	if all {
		if !ok(quiet("nix", "flake", "update", "--flake", decl)) {
			die("could not fetch the package index")
		}
		for _, p := range declared() {
			if field(p, "kind") == "nixpkgs" {
				writeIndex(p, "")
			}
		}
		transact("L1 update all")
		return
	}
	if len(pkgs) == 0 {
		die("usage: agentenv update <package>.. [--from <branch|version>]  |  agentenv update --all")
	}
	for _, p := range pkgs {
		if !goodName.MatchString(p) {
			die("bad name: %s", p)
		}
		if !isDeclared(p) {
			die("%s is not declared", p)
		}
		if field(p, "kind") != "nixpkgs" {
			die("%s was installed from a download address: update it by adding it again with the new address", p)
		}
	}
	if from == "" {
		channel, _ := os.ReadFile(decl + "/channel")
		from = strings.TrimRight(string(channel), "\n")
	}
	rev := latestRev(from)
	if rev == "" {
		die("could not resolve the package index")
	}
	for _, p := range pkgs {
		writeIndex(p, rev)
	}
	transact("L1 update " + strings.Join(pkgs, " ") + " -> index " + first(rev, 7))
}

func cmdUndo(args []string) { // undo one change (default: the latest) and leave the others in place
	needInit()
	c := "HEAD"
	if len(args) > 0 && args[0] != "" {
		c = args[0]
	}
	subj, code := g("log", "-1", "--format=%s", c)
	if code != 0 {
		die("no such change: %s", c)
	}
	if subj == "init" {
		die("nothing to undo")
	}
	if !ok(gq("revert", "--no-commit", c)) {
		if !ok(gq("revert", "--abort")) {
			must(g("reset", "-q", "--hard", "HEAD"))
		}
		die("cannot undo %s cleanly (a later change touched the same entry)", c)
	}
	if ok(g("diff", "--cached", "--quiet")) {
		fmt.Println("that change is no longer in effect (a later change already took it back); nothing to do")
		return
	}
	short, _ := g("rev-parse", "--short", c)
	transact("L1 undo [" + subj + "] (" + short + ")")
}

// ---- authority: who may do what is decided by a mode, kept apart from how changes are made.
//   open     the agent may add, remove, replace and restore on its own
//   guarded  the agent may add; anything that takes software away or changes it (remove, replace, restore)
//            becomes a recorded request that a person approves or denies            (default)
//   (a stricter mode where adds are requests too is not built)
// The mode is part of the declaration (decl/mode); only a person can change it.

func mode() string {
	m, err := os.ReadFile(decl + "/mode")
	if err != nil {
		return "guarded"
	}
	return strings.TrimRight(string(m), "\n")
}

func needsApproval() bool { return writer == "agent" && mode() == "guarded" }

func cmdMode(args []string) {
	needInit()
	if len(args) == 0 {
		fmt.Println(mode())
		return
	}
	if writer == "agent" {
		die("only a person can change the mode")
	}
	switch args[0] {
	case "open", "guarded":
	case "strict":
		die("the strict mode (adds need approval too) is not built yet")
	default:
		die("usage: agentenv mode [open|guarded]")
	}
	write(decl+"/mode", args[0]+"\n")
	needCommand = false
	transact("L1 mode " + args[0])
}

// request records what was asked (operation, what in words, effect lines, further fields) and changes nothing else.
func request(op, what, effect string, fields ...string) {
	id := first(gitBlobID(op+what+writer+fmt.Sprint(now())), 6)
	if err := os.MkdirAll(decl+"/pending", 0o777); err != nil {
		die("%v", err)
	}
	at := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	write(decl+"/pending/"+id+".json", jsonLine(append([]string{"op", op, "what", what, "by", writer, "at", at}, fields...)...))
	needCommand, failNames = false, nil
	commit("L1 request " + id + ": " + what)
	fmt.Printf("NOT DONE YET. Request %s is waiting for a person's approval: %s.\n", id, what)
	if effect != "" {
		fmt.Println("It would:")
		fmt.Println(effect)
	}
	fmt.Printf("Nothing has changed on this machine. Tell the person; they approve with: agentenv approve %s   (or refuse with: agentenv deny %s).\n", id, id)
	fmt.Println("Do not get the same result another way while it is waiting.")
}

// restoreEffect says what going back to a version would do, one line per entry, from `git diff --name-status`.
func restoreEffect(diff string) string {
	var lines []string
	index := false
	for _, l := range strings.Split(diff, "\n") {
		st, f, _ := strings.Cut(l, "\t")
		n := strings.TrimSuffix(f[strings.LastIndex(f, "/")+1:], ".json")
		switch {
		case l == "" || n == ".keep":
		case !strings.HasPrefix(f, sw+"/"): // flake.lock, flake.nix, channel
			index = true
		case st == "A":
			lines = append(lines, "  brings back "+n)
		case st == "D":
			lines = append(lines, "  removes "+n)
		default:
			lines = append(lines, "  puts "+n+" back to its earlier version")
		}
	}
	if index {
		lines = append(lines, "  puts the package index back to its earlier version")
	}
	return strings.Join(lines, "\n")
}

// doRestore puts only the software back; requests and the mode stay as they are.
func doRestore(version, msg string) {
	for _, f := range []string{sw, "flake.lock", "flake.nix", "channel"} {
		os.RemoveAll(decl + "/" + f)
		gq("checkout", "-q", version, "--", f)
	}
	transact(msg)
}

func cmdRestore(args []string) { // put the software back exactly as it was at a version; a new history entry, later history is kept
	needInit()
	if len(args) != 1 {
		die("usage: agentenv restore <version>   (versions are the ids shown by: agentenv history)")
	}
	v, code := g("rev-parse", "-q", "--verify", args[0]+"^{commit}")
	if code != 0 {
		die("no such version: %s (see the history for version ids)", args[0])
	}
	diff, _ := g("diff", "--name-status", "--no-renames", "HEAD", v, "--", sw, "flake.lock", "flake.nix", "channel") // all that doRestore puts back
	effect := restoreEffect(diff)
	if effect == "" {
		fmt.Printf("the software is already as it was at %s; nothing to do\n", first(v, 7))
		return
	}
	if needsApproval() {
		request("restore", "restore to "+first(v, 7), effect, "version", v)
		return
	}
	doRestore(v, "L1 restore to "+first(v, 7))
}

func pendingFile(id string) string {
	f := decl + "/pending/" + id + ".json"
	if !goodName.MatchString(id) || !isFile(f) {
		die("no pending request %s (see: agentenv status)", id)
	}
	return f
}

func cmdApprove(args []string) { // a person approves a pending request; it is applied now
	needInit()
	if len(args) != 1 {
		die("usage: agentenv approve <request id>")
	}
	id, f := args[0], pendingFile(args[0])
	op, what, by := jget(f, "op"), jget(f, "what"), jget(f, "by")
	version, all, name, url, patch := jget(f, "version"), jget(f, "names"), jget(f, "name"), jget(f, "url"), jget(f, "patch")
	if writer == by {
		die("%s asked for this, so %s cannot also approve it", by, by)
	}
	defer func() { // whatever stops the work: put the declaration back, the request file included, and say that it still waits
		if r := recover(); r != nil {
			gq("reset", "-q", "--hard", "HEAD")
			if isFile(f) {
				fmt.Fprintf(os.Stderr, "agentenv: request %s was not applied and is still waiting\n", id)
			}
			panic(r)
		}
	}()
	if err := os.Remove(f); err != nil {
		die("%v", err)
	}
	for _, p := range append(strings.Fields(all), name) { // a request file is only a file: its names are checked like any others
		if p != "" && !goodName.MatchString(p) {
			die("request %s holds a bad name: %s", id, p)
		}
	}
	msg := "L1 " + what + " (request " + id + " by " + by + ", approved by " + writer + ")"
	switch op {
	case "restore":
		doRestore(version, msg)
	case "remove":
		for _, p := range strings.Fields(all) {
			os.Remove(entry(p))
		}
		transact(msg)
	case "replace":
		if patch == "" {
			patch = "no"
		}
		addURL(name, url, patch)
		needCommand = false
		transact(msg)
	default:
		die("request %s has an unknown operation: %s", id, op)
	}
}

func cmdDeny(args []string) { // a person refuses a pending request; nothing is applied, the refusal is recorded
	needInit()
	if len(args) != 1 {
		die("usage: agentenv deny <request id>")
	}
	id, f := args[0], pendingFile(args[0])
	what, by := jget(f, "what"), jget(f, "by")
	if writer == by {
		die("%s asked for this, so %s cannot also decide it", by, by)
	}
	if err := os.Remove(f); err != nil {
		die("%v", err)
	}
	transact("L1 denied request " + id + ": " + what + " (asked by " + by + ", denied by " + writer + ")")
}

// ---- history, status, push, sync

func cmdHistory([]string) {
	needInit()
	fmt.Println(must(g("log", "--date=format:%Y-%m-%d %H:%M:%S", "--format=%h  %ad  %<(10)%an  %s")))
}

func cmdStatus([]string) {
	needInit()
	sys := thisSystem()
	head := must(g("rev-parse", "HEAD"))
	fmt.Printf("mode: %s\n", mode())
	fmt.Printf("declared (%d):\n", len(declared()))
	for _, p := range declared() {
		switch field(p, "kind") {
		case "nixpkgs":
			pin := ""
			if r := field(p, "rev"); r != "" {
				pin = ", own pin " + first(r, 7)
			}
			fmt.Printf("  %s  (package index%s)\n", p, pin)
		case "url":
			other := ""
			if r := field(p, "system"); r != sys {
				other = " — for " + r + ", NOT AVAILABLE on this system"
			}
			fmt.Printf("  %s  (from %s%s)\n", p, field(p, "url"), other)
		}
	}
	was := "none"
	if a, err := os.ReadFile(applied); err == nil {
		was = strings.TrimRight(string(a), "\n")
	}
	if head == was {
		target, err := filepath.EvalSymlinks(profile)
		if err != nil {
			target = profile
		}
		fmt.Printf("environment: built from %s (up to date), contents id %s\n", first(head, 7), first(filepath.Base(target), 12))
	} else {
		fmt.Printf("environment: PENDING, declaration is at %s, environment built from %s\n", first(head, 7), first(was, 7))
	}
	if hasRemote() {
		n := "all"
		if ok(g("rev-parse", "-q", "--verify", "origin/main")) {
			n = must(g("rev-list", "--count", "origin/main..HEAD"))
		}
		if n == "0" {
			fmt.Println("backup: pushed")
		} else {
			fmt.Printf("backup: %s change(s) NOT YET PUSHED\n", n)
		}
	} else {
		fmt.Println("backup: no remote configured (changes survive a restart, not a lost disk)")
	}
	pending, _ := filepath.Glob(decl + "/pending/*.json")
	for _, f := range pending {
		if isFile(f) {
			fmt.Printf("WAITING FOR APPROVAL: request %s: %s, asked by %s at %s\n",
				strings.TrimSuffix(filepath.Base(f), ".json"), jget(f, "what"), jget(f, "by"), jget(f, "at"))
		}
	}
	base, err := os.ReadFile(baseline)
	if err != nil { // an empty baseline: everything counts, which is too much to list
		fmt.Printf("undeclared executables on PATH: %d (no baseline was recorded on this machine, so every program on PATH counts; not listed)\n", len(pathExes()))
		return
	}
	known := map[string]bool{}
	for _, l := range strings.Split(string(base), "\n") {
		known[l] = true
	}
	var drift []string
	for _, p := range pathExes() {
		if !known[p] {
			drift = append(drift, p)
		}
	}
	if len(drift) == 0 {
		fmt.Println("undeclared executables on PATH: none")
	} else {
		fmt.Printf("undeclared executables on PATH (%d):\n", len(drift))
		for _, p := range drift {
			fmt.Printf("  %s\n", p)
		}
	}
}

func cmdPush([]string) {
	needInit()
	if !pushOnce() {
		die("push failed")
	}
	short, _ := g("rev-parse", "--short", "HEAD")
	fmt.Printf("pushed %s\n", short)
}

func cmdSync([]string) {
	needInit()
	must(g("pull", "-q", "--rebase", "origin", "main"))
	cmdApply(nil)
}
