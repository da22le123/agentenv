// Commands that report or copy: history, status, push, sync.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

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
