package main

// A fake Nix for the tests: no network, no store. git is the real program, in a temporary directory.

import (
	"crypto/sha1"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

type fakeNix struct {
	root      string              // holds the fake store
	git       string              // the real git
	commands  map[string][]string // package index: package -> the commands it ships
	broken    map[string]bool     // packages that are in the index but do not build
	providers map[string][]string // nix-locate: command -> packages that ship it
	downloads map[string]string   // url -> file list of the archive ("" for a single binary); anything else cannot be downloaded
	newest    string              // newest version of the package index
	offline   bool                // the package index cannot be fetched
}

var hex40 = regexp.MustCompile(`^[0-9a-f]{40}$`)

func (f *fakeNix) run(stderr io.Writer, name string, args ...string) (string, int) {
	if stderr == nil {
		stderr = io.Discard
	}
	all := strings.Join(args, " ")
	last := args[len(args)-1]
	switch {
	case name == "git":
		return system(stderr, f.git, args...)
	case name == "nix-env": // --profile P --set OUT
		os.Remove(args[1])
		os.Symlink(args[3], args[1])
		return "", 0
	case name == "tar" || name == "unzip": // the "archive" is a file that holds its own file list
		list, _ := os.ReadFile(last)
		return strings.TrimRight(string(list), "\n"), 0
	case strings.HasPrefix(all, "build "):
		return f.build(stderr, strings.TrimSuffix(last, "#default"))
	case strings.HasPrefix(all, "flake lock"), strings.HasPrefix(all, "flake update"):
		if f.offline {
			return "", 1
		}
		os.WriteFile(last+"/flake.lock", []byte(`{"nodes":{"nixpkgs":{"locked":{"rev": "`+f.newest+`"}}}}`+"\n"), 0o666)
		return "", 0
	case strings.HasPrefix(all, "flake metadata"):
		ref := last[strings.LastIndex(last, "/")+1:]
		if f.offline || ref == "nosuchbranch" {
			return "", 1
		}
		if !hex40.MatchString(ref) {
			ref = f.newest
		}
		return `{"locked":{"type":"github"},"revision":"` + ref + `"}`, 0
	case strings.HasPrefix(all, "eval "): // REF#legacyPackages.SYSTEM.NAME.name
		_, attr, _ := strings.Cut(last, "#legacyPackages."+thisSystem()+".")
		pkg := strings.TrimSuffix(attr, ".name")
		if _, known := f.commands[pkg]; known && strings.HasPrefix(last, "github:NixOS/nixpkgs/") {
			return pkg + "-1.0", 0
		}
		return "", 1
	case strings.HasPrefix(all, "shell "): // ... nix-locate ... /bin/COMMAND
		return strings.Join(f.providers[strings.TrimPrefix(last, "/bin/")], "\n"), 0
	case strings.HasPrefix(all, "store prefetch-file"):
		list, there := f.downloads[last]
		if !there {
			return "", 1
		}
		id := fmt.Sprintf("%x", sha1.Sum([]byte(last)))[:16]
		os.MkdirAll(f.root+"/store", 0o777)
		os.WriteFile(f.root+"/store/"+id, []byte(list), 0o666)
		return `{"hash":"sha256-` + id + `=","storePath":"` + f.root + "/store/" + id + `"}`, 0
	}
	panic("fake nix: unexpected call: " + name + " " + all)
}

// build makes a directory with one empty program per command; equal declarations give the same directory.
func (f *fakeNix) build(stderr io.Writer, decl string) (string, int) {
	lock, _ := os.ReadFile(decl + "/flake.lock")
	sum := sha1.New()
	sum.Write(lock)
	var bins []string
	files, _ := filepath.Glob(decl + "/software/*.json")
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".json")
		j, _ := os.ReadFile(file)
		fmt.Fprintf(sum, "%s %s", name, j)
		switch jvalue(string(j), "kind") {
		case "nixpkgs":
			cmds, known := f.commands[jvalue(string(j), "attr")]
			if !known || f.broken[name] {
				fmt.Fprintf(stderr, "warning: Git tree '%s' is dirty\n\nerror: one\ntwo\nthree\nfour\nfive\nsix\n(stack trace truncated; use '--show-trace' to show the full trace)\nerror: cannot build '%s'\n", decl, name)
				return "", 1
			}
			bins = append(bins, cmds...)
		case "url":
			if jvalue(string(j), "system") == thisSystem() {
				bins = append(bins, name)
			}
		}
	}
	out := fmt.Sprintf("%s/store/%x-agent-env", f.root, sum.Sum(nil)[:16])
	os.MkdirAll(out+"/bin", 0o777)
	for _, b := range bins {
		os.WriteFile(out+"/bin/"+b, nil, 0o777)
	}
	return out, 0
}

// ---- one machine

type host struct {
	t    *testing.T
	nix  *fakeNix
	home string // AGENTENV_HOME
	decl string
	path string // the only directory on PATH
}

type result struct {
	out, err string
	code     int
}

const (
	revA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	revB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	yq1  = "https://github.com/mikefarah/yq/releases/download/v4.44.3/yq_linux_arm64"
	yq2  = "https://github.com/mikefarah/yq/releases/download/v4.45.1/yq_linux_arm64"
	fzf  = "https://github.com/junegunn/fzf/releases/download/v0.55.0/fzf-0.55.0-linux_arm64.tar.gz"
	docs = "https://example.org/docs.zip"
)

// newHost gives an empty machine with the fake Nix; nothing is initialised yet.
func newHost(t *testing.T) *host {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	tmp := t.TempDir()
	nix := &fakeNix{root: tmp, git: git, newest: revA, broken: map[string]bool{"brokenpkg": true},
		commands: map[string][]string{"jq": {"jq"}, "ripgrep": {"rg"}, "fd": {"fd"}, "tree": {"tree"}, "poppler-utils": {"pdftotext", "pdfinfo"},
			"p7zip": {"7z"}, "librsvg": {"rsvg-convert"}, "zlib": nil, "brokenpkg": {"brokenpkg"}},
		providers: map[string][]string{"pdftotext": {"poppler-utils.out", "(xpdf.out)", "notinthisindex.out"}, "rsvg-convert": {"librsvg.out"}, "jq": {"jq.out"}, "rg": {"ripgrep.out"}},
		downloads: map[string]string{yq1: "", yq2: "", fzf: "fzf\n", docs: "docs/\ndocs/README\ndocs/LICENSE.txt\ndocs/guide.pdf\n",
			"https://example.org/tools.tgz": "tools/\ntools/LICENSE\ntools/README.md\ntools/bin/\ntools/bin/alpha\ntools/bin/beta\ntools/Makefile\ntools/man/alpha.1\n"},
	}
	command, startPush, retryWait = nix.run, func() { pushOnce() }, 0
	t.Cleanup(func() { command = system })
	os.Mkdir(tmp+"/path", 0o777)
	os.WriteFile(tmp+"/gitconfig", nil, 0o666)
	for k, v := range map[string]string{"HOME": tmp, "PATH": tmp + "/path", "GIT_CONFIG_GLOBAL": tmp + "/gitconfig", "GIT_CONFIG_NOSYSTEM": "1",
		"AGENTENV_NIXPKGS": "", "AGENTENV_INDEX_DB": ""} {
		t.Setenv(k, v)
	}
	return &host{t: t, nix: nix, home: tmp + "/.agentenv", decl: tmp + "/.agentenv/decl", path: tmp + "/path"}
}

// initHost gives a machine that is initialised and in the given mode ("" leaves the default).
func initHost(t *testing.T, mode string) *host {
	t.Helper()
	h := newHost(t)
	h.ok("developer", "init")
	if mode != "" {
		h.ok("developer", "mode", mode)
	}
	return h
}

// other is a second machine that shares the fake Nix.
func (h *host) other(name string) *host {
	home := filepath.Dir(h.home) + "/" + name
	return &host{t: h.t, nix: h.nix, home: home, decl: home + "/decl", path: h.path}
}

// run runs one agentenv command line as the given writer ("" = AGENTENV_WRITER not set).
func (h *host) run(writer string, args ...string) result {
	h.t.Helper()
	h.t.Setenv("AGENTENV_WRITER", writer)
	h.t.Setenv("AGENTENV_HOME", h.home)
	dir := h.t.TempDir()
	out, _ := os.Create(dir + "/out")
	errs, _ := os.Create(dir + "/err")
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = out, errs
	code := agentenv(args)
	os.Stdout, os.Stderr = oldOut, oldErr
	out.Close()
	errs.Close()
	o, _ := os.ReadFile(dir + "/out")
	e, _ := os.ReadFile(dir + "/err")
	return result{string(o), string(e), code}
}

func (h *host) ok(writer string, args ...string) result {
	h.t.Helper()
	r := h.run(writer, args...)
	if r.code != 0 {
		h.t.Fatalf("agentenv %v: exit %d\n%s%s", args, r.code, r.out, r.err)
	}
	return r
}

func (h *host) git(args ...string) string {
	h.t.Helper()
	out, code := system(os.Stderr, h.nix.git, append([]string{"-C", h.decl}, args...)...)
	if code != 0 {
		h.t.Fatalf("git %v: exit %d", args, code)
	}
	return out
}

func (h *host) head() string                { return h.git("rev-parse", "HEAD") }
func (h *host) subjects() string            { return h.git("log", "--format=%an: %s") }
func (h *host) versionOf(msg string) string { return h.git("log", "-1", "--format=%h", "--grep", msg) }
func (h *host) entryText(name string) string {
	b, _ := os.ReadFile(h.decl + "/software/" + name + ".json")
	return string(b)
}

func (h *host) contentsID() string {
	p, _ := filepath.EvalSymlinks(h.home + "/profile")
	return filepath.Base(p)
}

func (h *host) bins() string { // the commands on the agent's path
	var all []string
	for n := range names(h.home + "/profile/bin") {
		all = append(all, n)
	}
	sort.Strings(all)
	return strings.Join(all, " ")
}

func (h *host) pending() []string { // ids of the requests that wait
	files, _ := filepath.Glob(h.decl + "/pending/*.json")
	for i, f := range files {
		files[i] = strings.TrimSuffix(filepath.Base(f), ".json")
	}
	return files
}

// unchanged checks that a refused command left no trace: same version, clean declaration, same environment.
func (h *host) unchanged(what, head, contents string) {
	h.t.Helper()
	if h.head() != head || h.git("status", "--porcelain") != "" || h.contentsID() != contents {
		h.t.Errorf("%s: the declaration or the environment changed", what)
	}
}

// done is the line a finished transaction prints: "<message>  [<version>, by <writer>, <n> ms]".
func done(msg, writer string) *regexp.Regexp {
	return regexp.MustCompile(`^` + regexp.QuoteMeta(msg) + `  \[[0-9a-f]{7}, by ` + writer + `, \d+ ms\]\n$`)
}

func (r result) wantOut(t *testing.T, re *regexp.Regexp) {
	t.Helper()
	if r.code != 0 || !re.MatchString(r.out) {
		t.Errorf("exit %d, output %q %q, want %s", r.code, r.out, r.err, re)
	}
}

// wantFail checks a refusal: exit code 1, nothing on standard output, exactly this on standard error.
func (r result) wantFail(t *testing.T, stderr string) {
	t.Helper()
	if r.code != 1 || r.out != "" || r.err != stderr {
		t.Errorf("exit %d, stdout %q, stderr:\n%s\nwant exit 1 with:\n%s", r.code, r.out, r.err, stderr)
	}
}
