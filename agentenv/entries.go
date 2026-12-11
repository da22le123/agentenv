// Entries: one JSON file per tool in software/, and what is on PATH.
package main

import (
	"encoding/json"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"syscall"
)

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
