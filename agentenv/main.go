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
// This is a port of the bash script ../legacy/agentenv; that script is the specification.
package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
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
