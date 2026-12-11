package main

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

// The flake written by init must be the one in the script, byte for byte.
func TestFlakeTemplateMatchesScript(t *testing.T) {
	script, err := os.ReadFile("../legacy/agentenv")
	if err != nil {
		t.Skip("the bash script is not next to this directory")
	}
	_, rest, _ := strings.Cut(string(script), "flake=$(cat <<'NIX'\n")
	want, _, _ := strings.Cut(rest, "NIX\n)")
	if flakeTemplate != want {
		t.Error("flake.nix.tmpl differs from the heredoc in ../legacy/agentenv")
	}
}

func TestEntriesAreJSONAndReadBack(t *testing.T) {
	for _, e := range []string{indexEntry("jq", ""), indexEntry("jq", strings.Repeat("a", 40)),
		urlEntry("https://example.org/x.tar.gz", "sha256-abc=", "aarch64-linux", "no")} {
		var m map[string]string
		if err := json.Unmarshal([]byte(e), &m); err != nil {
			t.Fatalf("%s: %v", e, err)
		}
		for k, v := range m {
			if got := jvalue(e, k); got != v {
				t.Errorf("%s: %s = %q, want %q", e, k, got, v)
			}
		}
	}
	if got := indexEntry("jq", ""); got != "{\"kind\":\"nixpkgs\",\"attr\":\"jq\",\"rev\":\"\"}\n" {
		t.Errorf("index entry format changed: %q", got)
	}
	// byte for byte what the script's printf writes
	if got, want := urlEntry("https://example.org/x?a=1&b=2", "sha256-abc+/=", "aarch64-linux", "yes"), `{"kind":"url","url":"https://example.org/x?a=1&b=2","hash":"sha256-abc+/=","system":"aarch64-linux","patch":"yes"}`+"\n"; got != want {
		t.Errorf("url entry format changed: %q", got)
	}
	if got, want := jsonLine("op", "remove", "what", "remove jq fd", "by", "agent", "at", "2026-12-11T10:00:00Z", "names", "jq fd"), `{"op":"remove","what":"remove jq fd","by":"agent","at":"2026-12-11T10:00:00Z","names":"jq fd"}`+"\n"; got != want {
		t.Errorf("request format changed: %q", got)
	}
	if jvalue(jsonLine("url", `a"b\c`), "url") != `a"b\c` {
		t.Error("a value with a quote and a backslash does not survive")
	}
	if jvalue(`{"kind": "url", "url": "x"}`, "url") != "x" || jvalue(`not json "url":"y"`, "url") != "y" {
		t.Error("JSON with spaces, or a damaged file, is not read")
	}
	req := `{"op":"remove","what":"remove jq fd","by":"agent","at":"2026-12-11T10:00:00Z","names":"jq fd"}`
	if jvalue(req, "names") != "jq fd" || jvalue(req, "name") != "" || jvalue(req, "op") != "remove" {
		t.Error("request fields are not read back correctly")
	}
}

func TestURLCheck(t *testing.T) {
	for url, good := range map[string]bool{
		"https://github.com/a/b/releases/download/v1/x": true, "http://github.com/x": false, "/tmp/x": false,
		"https://localhost/x": false, "https://localhost:8443/x": false, "https://box.local/x": false, "https://10.0.0.5/x": false,
		"https://192.168.1.2/x": false, "https://172.16.0.1/x": false, "https://172.32.0.1/x": true, "https://[::1]/x": false,
		"https://100.example.org/x": true,
		// host parsing: user names, upper case, a trailing dot, IPv6 in any spelling
		"https://user@127.0.0.1/x": false, "https://user:secret@github.com/x": false, "https://github.com@localhost/x": false,
		"https://LOCALHOST/x": false, "https://Box.Local:8443/x": false, "https://localhost./x": false,
		"https://[fe80::1]:8443/x": false, "https://[::1": false,
		"https://GitHub.com/a/b?x=1#y": true, "https://example.org:8443/a%20b": true,
	} {
		if (urlProblem(url) == "") != good {
			t.Errorf("%s: accepted = %v, want %v", url, !good, good)
		}
	}
}

func TestURLProblemMessages(t *testing.T) { // the texts of check_url; the host is named as it is known on the network
	const local = " only exists on this machine or network, so another machine could not rebuild from it. Give the original public download address (for example the release file on the project's site), not a local copy."
	for url, want := range map[string]string{
		"ftp://example.org/x":       "give a public https download address (got: ftp://example.org/x)",
		"https://user@127.0.0.1/x":  "give a public https download address without a user name in it (got: https://user@127.0.0.1/x)",
		"https://localhost:8080/yq": "localhost" + local,
		"https://LOCALHOST/yq":      "localhost" + local,
		"https://192.168.1.4/yq":    "192.168.1.4" + local,
	} {
		if got := urlProblem(url); got != want {
			t.Errorf("%s:\n%s", url, got)
		}
	}
}

func TestProgramsInArchive(t *testing.T) {
	files := "pkg/\npkg/LICENSE\npkg/README.md\npkg/bin/\npkg/bin/tool\npkg/bin/helper\npkg/doc/tool.1"
	if found, _ := programsIn(files, "tool"); !found {
		t.Error("tool not found")
	}
	if found, others := programsIn(files, "other"); found || others != " tool helper" {
		t.Errorf("got %v %q", found, others)
	}
}

func TestRestoreEffect(t *testing.T) {
	diff := "A\tsoftware/jq.json\nD\tsoftware/fd.json\nM\tsoftware/yq.json\nD\tsoftware/.keep\nR070\tsoftware/bat.json\tsoftware/lz4.json"
	want := "  brings back jq\n  removes fd\n  puts yq back to its earlier version\n  puts lz4 back to its earlier version"
	if got := restoreEffect(diff); got != want {
		t.Errorf("got:\n%s", got)
	}
	if got := restoreEffect("M\tflake.lock\nM\tchannel\nD\tsoftware/fd.json"); got != "  removes fd\n  puts the package index back to its earlier version" {
		t.Errorf("got:\n%s", got)
	}
	if restoreEffect("") != "" {
		t.Error("no difference must give no effect")
	}
}

func TestVariants(t *testing.T) {
	for name, want := range map[string][]string{
		"nosuchpackage123": nil,
		"p7zip-full":       {"p7zip"},
		"rsvg-convert":     {"rsvg"},
		"librsvg2-bin":     {"librsvg2", "rsvg2-bin"},
		"JQ":               {"jq"},
	} {
		if got := variants(name); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
}

func TestGitBlobID(t *testing.T) { // `printf hello | git hash-object --stdin`
	if got := gitBlobID("hello"); got != "b6fc4c620b67d95f953a5c1c1230aaab5db5a1b0" {
		t.Error(got)
	}
}

// A program that is not installed: silent where the script says 2>/dev/null (unzip, tar, nix), a message otherwise.
func TestMissingProgramIsQuietWhenErrorsAreHidden(t *testing.T) {
	said := func(call func(string, ...string) (string, int)) string {
		f, _ := os.Create(t.TempDir() + "/err")
		old := os.Stderr
		os.Stderr = f
		out, code := call("/nonexistent/program", "x")
		os.Stderr = old
		f.Close()
		if out != "" || code != 127 {
			t.Errorf("got %q, exit %d", out, code)
		}
		b, _ := os.ReadFile(f.Name())
		return string(b)
	}
	if got := said(quiet); got != "" {
		t.Errorf("quiet call printed %q", got)
	}
	if got := said(run); !strings.HasPrefix(got, "agentenv: ") {
		t.Errorf("visible call printed %q", got)
	}
}
