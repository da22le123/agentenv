package main

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// Authority: who may do what is decided by a mode, kept apart from how changes are made.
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
