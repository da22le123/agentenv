package main

// Finding a package: by its exact name in the pinned index, or by the name of a command it ships.

import (
	"crypto/sha1"
	"fmt"
	"os"
	"regexp"
	"strings"
)

var lockedRev = regexp.MustCompile(`"rev": *"([0-9a-f]{40})"`)

func pinnedRef() string { // the package index version the environment is pinned to
	lock, _ := os.ReadFile(decl + "/flake.lock")
	m := lockedRev.FindSubmatch(lock)
	if m == nil {
		fmt.Fprintln(os.Stderr, "agentenv: no package index pin found")
		return ""
	}
	return "github:NixOS/nixpkgs/" + string(m[1])
}

// pkgVersion returns "name-version" if the pinned index has a package with exactly this name, else nothing.
func pkgVersion(name string) string {
	v, _ := quiet("nix", "eval", "--raw", pinnedRef()+"#legacyPackages."+thisSystem()+"."+name+".name")
	return v
}

func providers(command string) []string { // packages that ship a command with this name (at most 6)
	db := "github:nix-community/nix-index-database"
	if b, err := os.ReadFile(homeDir + "/indexdb"); err == nil {
		db = strings.TrimRight(string(b), "\n")
	}
	out, _ := quiet("nix", "shell", db+"#nix-index-with-db", "-c", "nix-locate", "--minimal", "--whole-name", "--at-root", "/bin/"+command)
	var pkgs []string
	for _, a := range strings.Fields(out) {
		if !strings.HasPrefix(a, "(") && len(pkgs) < 6 {
			pkgs = append(pkgs, strings.TrimSuffix(a, ".out"))
		}
	}
	return pkgs
}

// lookup returns everything known about one word: is it a package, and which packages ship a command of that name.
func lookup(w string) []string {
	var lines []string
	if v := pkgVersion(w); v != "" {
		lines = append(lines, "  "+w+"  (package "+v+")")
	}
	for _, p := range providers(w) {
		if p == w {
			continue
		}
		if v := pkgVersion(p); v != "" {
			lines = append(lines, "  "+p+"  (package "+v+", provides the command "+w+")")
		}
	}
	return lines
}

// variants are the other spellings tried for an unknown name: lower case, and without distribution-style endings.
func variants(name string) []string {
	lower := strings.ToLower(name)
	all := []string{lower}
	for _, end := range []string{"-full", "-utils", "-tools", "-bin", "-cli", "-dev", "-common"} {
		all = append(all, strings.TrimSuffix(lower, end))
	}
	head, _, _ := strings.Cut(lower, "-")
	all = append(all, strings.TrimPrefix(lower, "lib"), head)
	seen := map[string]bool{name: true, "": true}
	var out []string
	for _, v := range all {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

// suggest is called when a name was not found: it tries the name as a command, and the variants as package or command.
// (The script stops here without a message as soon as one variant finds nothing; this version carries on.)
func suggest(name string) {
	var found []string
	for _, v := range variants(name) {
		found = append(found, lookup(v)...)
	}
	for _, l := range lookup(name) {
		if !strings.HasPrefix(l, "  "+name+"  ") {
			found = append(found, l)
		}
	}
	fmt.Fprintf(os.Stderr, "No package named '%s' in the index.\n", name)
	if len(found) == 0 {
		fmt.Fprintln(os.Stderr, "Try: search with the name of the command you need.")
		return
	}
	fmt.Fprintln(os.Stderr, "Closest matches (use one of these names):")
	seen := map[string]bool{}
	for _, l := range found {
		if !seen[l] {
			seen[l] = true
			fmt.Fprintln(os.Stderr, l)
		}
	}
}

func cmdSearch(args []string) { // find a package by its name or by the name of a command it ships
	needInit()
	if len(args) == 0 {
		die("usage: agentenv search <package or command name>...")
	}
	hit := false
	for _, w := range args {
		if !goodName.MatchString(w) {
			continue
		}
		if lines := lookup(w); len(lines) > 0 {
			fmt.Println(w + ":")
			fmt.Println(strings.Join(lines, "\n"))
			hit = true
		}
	}
	if !hit {
		fmt.Println("Nothing in the index is named like that, as a package or as a command.")
		fmt.Println("Search for the command you want to run (for example 7z, pdftotext, convert), not for a description.")
		return
	}
	fmt.Println("install with: add <package name>")
}

func gitBlobID(content string) string { // what `git hash-object --stdin` prints for this content
	return fmt.Sprintf("%x", sha1.Sum([]byte(fmt.Sprintf("blob %d\x00%s", len(content), content))))
}
