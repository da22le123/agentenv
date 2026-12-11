// Commands that change the software: init, apply, add, remove, update, undo.
package main

import (
	_ "embed"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
)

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
