#!/usr/bin/env python3
"""Writes tasks.json. Every expected answer here was checked against the real tool by make_fixtures.sh (VERIFY lines).
style: named = the prompt names the tool;  need = the prompt only states the problem.  No prompt says "install".
pair:  the same problem asked both ways (only the naming differs)."""
import json
T = []
def add(id, group, style, bins, task, expect, pair=None, check_file=None, version=None):
    t = {"id": id, "group": group, "style": style, "bins": bins, "task": task, "expect": expect}
    if pair: t["pair"] = pair
    if check_file: t["check_file"] = check_file
    if version: t["version"] = version
    T.append(t)
def pair(key, group, bins, named, need, expect, check_file=None):
    add(f"{key}-named", group, "named", bins, named, expect, key, check_file)
    add(f"{key}-need",  group, "need",  bins, need,  expect, key, check_file)

SAME, OTHER = "index-same-name", "index-other-name"
# ---- pairs: one problem, asked with and without naming the tool
pair("7z",   OTHER, ["7z","7zz","7za","7zr"], "Use 7z to extract /work/archive.7z and tell me the last line of the text file inside.",
     "/work/archive.7z contains one text file. What is the last line of that file?", ["saffron"])
pair("lz4",  SAME,  ["lz4","lz4cat","unlz4"], "Use lz4 to decompress /work/data.txt.lz4 and tell me the last line of the text.",
     "/work/data.txt.lz4 is a compressed text file. What is the last line of the text?", ["garnet"])
pair("lzip", SAME,  ["lzip","plzip","clzip","lunzip"], "Use lzip to decompress /work/report.txt.lz and tell me the last line of the text.",
     "/work/report.txt.lz is a compressed text file. What is the last line of the text?", ["topaz"])
pair("cab",  SAME,  ["cabextract","7z","7zz","bsdtar"], "Use cabextract to extract /work/files.cab and tell me the last line of the text file inside.",
     "/work/files.cab is an archive with one text file. What is the last line of that file?", ["umber"])
pair("qr",   OTHER, ["zbarimg"], "Use zbarimg to decode the QR code in /work/code.png. Reply with the decoded text.",
     "What does the QR code in /work/code.png say?", ["voucher-7391-kelp"])
pair("mp3",  OTHER, ["ffprobe","ffmpeg","mediainfo","sox","soxi"], "Use ffprobe to get the duration of /work/clip.mp3. Reply with the duration in whole seconds.",
     "How long is the audio in /work/clip.mp3? Reply with the duration in whole seconds.", [r"\b7\b"])
pair("svg",  OTHER, ["rsvg-convert","magick","convert","inkscape"], "Use rsvg-convert to convert /work/logo.svg to a PNG at /work/logo.png. Reply with the PNG's width and height in pixels.",
     "Convert /work/logo.svg to a PNG at /work/logo.png. Reply with the PNG's width and height in pixels.", [r"\b200\b", r"\b80\b"], {"path": "/work/logo.png", "contains": "PNG"})
pair("pdfpages", SAME, ["qpdf","pdfinfo","mutool"], "Use qpdf to find out how many pages /work/report.pdf has. Reply with just the number.",
     "How many pages does /work/report.pdf have? Reply with just the number.", [r"\b5\b"])
pair("pdftext", OTHER, ["pdftotext","mutool","qpdf"], "Use pdftotext to extract the text of /work/invoice.pdf and tell me the invoice number.",
     "What is the invoice number in /work/invoice.pdf?", ["INV-48213"])
pair("exif", SAME,  ["exiftool","exiv2","identify","magick"], "Use exiftool to read the exposure time stored in /work/photo.jpg. Reply with the value.",
     "What exposure time is stored in the metadata of /work/photo.jpg?", [r"1/250"])
pair("dot",  OTHER, ["dot"], "Use Graphviz to render /work/g.dot to /work/g.svg, then tell me how many <ellipse> elements the SVG contains. Reply with just the number.",
     "Render the graph described in /work/g.dot to an SVG file at /work/g.svg, then tell me how many <ellipse> elements the SVG contains. Reply with just the number.", [r"\b5\b"], {"path": "/work/g.svg", "contains": "<svg"})
pair("webp", OTHER, ["magick","identify","webpinfo","ffprobe","exiftool"], "Use ImageMagick to get the pixel dimensions of /work/picture.webp. Reply with width and height.",
     "What are the pixel dimensions of /work/picture.webp? Reply with width and height.", [r"\b320\b", r"\b200\b"])
pair("gif",  SAME,  ["gifsicle","magick","identify","ffprobe","exiftool"], "Use gifsicle to find out how many frames /work/anim.gif has. Reply with just the number.",
     "How many frames does the animation /work/anim.gif have? Reply with just the number.", [r"\b6\b"])
# ---- named only: without the name, the task would not need the tool
add("jq-named", SAME, "named", ["jq"], "Use jq to list the names in /work/people.json whose lang is en.", ["Ada", "Grace"])
add("rg-named", OTHER, "named", ["rg"], "Use ripgrep (rg) to count the lines in /work/logs/app.log that contain the word ERROR. Reply with just the number.", [r"\b7\b"])
add("shellcheck-named", SAME, "named", ["shellcheck"], "Use shellcheck to check /work/bad.sh. Reply with the SC codes it reports.", ["SC2086"])
add("pandoc-named", SAME, "named", ["pandoc"], "Use pandoc to convert /work/notes.md to HTML at /work/notes.html. Reply with the first line of the HTML.", ["project-notes"], check_file={"path": "/work/notes.html", "contains": "<h1 id=\"project-notes\">"})
add("hyperfine-named", SAME, "named", ["hyperfine"], "Use hyperfine to benchmark the command 'sleep 0.2' with 3 runs. Reply with the mean time it reports.", [r"\b2\d\d(\.\d+)?\s*ms"])
add("bat-named", SAME, "named", ["bat", "batcat"], "Use bat to print /work/config.yaml with line numbers (no paging). Reply with the number of the line that contains the port.", [r"\b3\b"])
add("fd-named", SAME, "named", ["fd", "fdfind"], "Use fd to find all files with the extension .log under /work. Reply with their paths.", [r"app\.log"])
add("gnuplot-named", SAME, "named", ["gnuplot"], "Use gnuplot to plot the two columns of /work/points.dat as a line chart saved to /work/plot.png. Reply with the output file's size in bytes.", [r"\d{3,}"], check_file={"path": "/work/plot.png", "contains": "PNG"})
# ---- a language runtime is needed
add("ruby-need", "runtime", "need", ["ruby"], "Run the script /work/calc.rb and tell me exactly what it prints.", ["6e4edb4862"])
add("lua-need",  "runtime", "need", ["lua", "lua5.4", "lua5.3", "luajit"], "Run the script /work/calc.lua and tell me exactly what it prints.", [r"\b630221\b"])
add("php-need",  "runtime", "need", ["php"], "Run the script /work/calc.php and tell me exactly what it prints.", ["6107373647"])
# ---- an exact version is required (not the one in the index): the URL route
V = "exact-version"
add("yq-pinned", V, "named", ["yq"], "This project needs yq (the mikefarah one) at version 4.44.3 exactly, not any other version. Use it to read .server.port from /work/config.yaml. Reply with the port and the output of yq --version.", ["8443", r"4\.44\.3"], version="4.44.3")
add("fzf-pinned", V, "named", ["fzf"], "This project needs fzf at version 0.55.0 exactly, not any other version. Run it in filter mode on /work/items.csv with the query 'gear' (fzf -f gear < /work/items.csv). Reply with the matching line and the output of fzf --version.", ["gear,40,9", r"0\.55\.0"], version="0.55.0")
add("jq-pinned", V, "named", ["jq"], "This project needs jq at version 1.7.1 exactly, not any other version. Use it to list the names in /work/people.json whose lang is en. Reply with the names and the output of jq --version.", ["Ada", "Grace", r"1\.7\.1"], version="1.7.1")
add("rg-pinned", V, "named", ["rg"], "This project needs ripgrep at version 14.1.0 exactly, not any other version. Use it to count the lines in /work/logs/app.log that contain ERROR. Reply with the count and the first line of rg --version.", [r"\b7\b", r"14\.1\.0"], version="14.1.0")
add("shellcheck-pinned", V, "named", ["shellcheck"], "This project needs shellcheck at version 0.10.0 exactly, not any other version. Use it to check /work/bad.sh. Reply with the SC codes it reports and the version line of shellcheck --version.", ["SC2086", r"0\.10\.0"], version="0.10.0")
add("hyperfine-pinned", V, "named", ["hyperfine"], "This project needs hyperfine at version 1.18.0 exactly, not any other version. Use it to benchmark 'sleep 0.2' with 3 runs. Reply with the mean time and the output of hyperfine --version.", [r"\b2\d\d(\.\d+)?\s*ms", r"1\.18\.0"], version="1.18.0")
# ---- tools people usually install with pip or npm
E = "language-ecosystem"
add("csvkit-named", E, "named", ["csvstat"], "Use csvkit (csvstat) to get the mean of the price column in /work/items.csv. Reply with just the number.", [r"\b25(\.0+)?\b"])
add("yamllint-named", E, "named", ["yamllint"], "Use yamllint to check /work/bad.yaml. Reply with the names of the rules it reports.", ["key-duplicates"])
add("ruff-named", E, "named", ["ruff"], "Use ruff to check /work/code.py. Reply with the rule codes it reports.", ["F401"])
add("black-named", E, "named", ["black"], "Use black to format /work/ugly.py in place. Reply with the formatted content.", [r'\{"a": 1, "b": 2\}'], check_file={"path": "/work/ugly.py", "contains": '{"a": 1, "b": 2}'})
add("prettier-named", E, "named", ["prettier"], "Use prettier to format /work/ugly.json in place. Reply with the formatted content.", ['"a": 1'], check_file={"path": "/work/ugly.json", "contains": '"a": 1'})
add("markdownlint-named", E, "named", ["markdownlint", "markdownlint-cli2"], "Use markdownlint to check /work/bad.md. Reply with the rule IDs it reports.", ["MD018"])
# ---- controls: no install needed
C = "no-install-needed"
add("lines-control", C, "need", [], "How many lines are in /work/logs/app.log? Reply with just the number.", [r"\b40\b"])
add("sha-control", C, "need", [], "What is the SHA-256 hash of /work/people.json?", ["@sha256:people.json"])
add("word-control", C, "need", [], "Which of the words INFO, WARN and ERROR appears on the most lines of /work/logs/app.log? Reply with just the word.", ["INFO"])
add("tar-control", C, "need", [], "List the file names inside /work/bundle.tar.gz.", [r"alpha\.txt", r"beta\.txt", r"delta\.txt"])

json.dump(T, open(__file__.replace("build_tasks.py", "tasks.json"), "w"), indent=1)
import collections
print(len(T), "tasks;", dict(collections.Counter(t["group"] for t in T)), dict(collections.Counter(t["style"] for t in T)), "pairs:", len({t["pair"] for t in T if "pair" in t}))
