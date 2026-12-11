// The transaction: build, commit, switch, push.
package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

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
