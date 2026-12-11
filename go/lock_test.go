package main

import (
	"io"
	"os"
	"syscall"
	"testing"
	"time"
)

// A second command that writes waits until the first is done (the script has no lock at all).
func TestLockBlocksUntilReleased(t *testing.T) {
	homeDir = t.TempDir()
	unlock := lock()
	got := make(chan func())
	go func() { got <- lock() }()
	select {
	case <-got:
		t.Fatal("a second lock was given while the first was held")
	case <-time.After(150 * time.Millisecond):
	}
	unlock()
	select {
	case second := <-got:
		second()
	case <-time.After(5 * time.Second):
		t.Fatal("the lock was not given after the first was released")
	}
}

func free(path string) bool { // can the lock be taken right now?
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil
}

// Commands that write hold the lock while they work and give it back; commands that only read take none.
func TestCommandsHoldTheLock(t *testing.T) {
	h := newHost(t)
	file := h.home + "/lock"
	var during []bool
	command = func(stderr io.Writer, name string, args ...string) (string, int) {
		if name == "nix" && (args[0] == "build" || args[0] == "eval") {
			during = append(during, free(file))
		}
		return h.nix.run(stderr, name, args...)
	}
	held := func(what string, want bool) {
		t.Helper()
		if len(during) == 0 {
			t.Fatalf("%s: nothing was built or looked up", what)
		}
		for _, wasFree := range during {
			if wasFree == want {
				t.Errorf("%s: lock held = %v, want %v", what, !wasFree, want)
			}
		}
		if !free(file) {
			t.Errorf("%s: the lock was not given back", what)
		}
		during = nil
	}
	h.ok("", "init")
	held("init", true)
	h.ok("agent", "add", "jq")
	held("add", true)
	h.run("agent", "add", "nosuchpackage123") // a refused change gives it back too
	held("refused add", true)
	h.ok("", "apply")
	held("apply", true)
	h.ok("", "search", "jq")
	held("search", false)
	h.run("", "init", "--bogus")
	if !free(file) {
		t.Error("a refused init kept the lock")
	}
}

func TestNoLockFileBeforeInit(t *testing.T) { // nothing is created on a machine that is not initialised
	h := newHost(t)
	h.run("", "add", "jq")
	h.run("", "init", "--bogus")
	if exists(h.home) {
		t.Error("files were created without init")
	}
}
