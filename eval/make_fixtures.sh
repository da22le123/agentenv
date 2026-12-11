# Run inside the experiment image with the fixtures folder mounted at /fx.
# Writes deterministic input files, then checks every expected answer with the real tool (lines starting VERIFY).
set -e; cd /fx; rm -rf ./* ; mkdir -p logs
python3 - <<'PY'
import zlib, io, tarfile
open("people.json","w").write('[{"name":"Ada","lang":"en"},{"name":"Linus","lang":"fi"},{"name":"Grace","lang":"en"}]\n')
lines=[]
for i in range(1,41):
    lvl = "ERROR" if i in (3,9,14,20,27,33,38) else "WARN" if i in (5,11,22,30) else "INFO"
    lines.append(f"2026-12-01T10:{i:02d}:00Z {lvl} request {1000+i} handled")
open("logs/app.log","w").write("\n".join(lines)+"\n")
body=lambda last: "\n".join(f"row {i}" for i in range(1,200))+"\n"+last+"\n"
open("data.txt","w").write(body("the magic word is garnet"))
open("report.txt","w").write(body("the magic word is topaz"))
# long enough that the archive really compresses them: the answer must not be readable in the archive's raw bytes
open("note.txt","w").write(body("the stored colour is saffron")); open("memo.txt","w").write(body("the stored colour is umber"))
open("g.dot","w").write("digraph g { a -> b; b -> c; c -> d; d -> e; a -> e; }\n")
open("config.yaml","w").write("server:\n  host: kestrel.internal\n  port: 8443\nfeatures:\n  - search\n  - export\n")
open("items.csv","w").write("name,price,qty\nbolt,10,1\nnut,20,2\nwasher,30,3\ngear,40,9\n")
open("ugly.json","w").write('{"a":1,"b":[1,2,3],"c":{"d":true}}\n')
open("bad.sh","w").write('#!/bin/sh\necho $1\n')
open("notes.md","w").write("# Project notes\n\nFirst paragraph.\n\n- one\n- two\n")
open("bad.yaml","w").write("---\na: 1\na: 2\n")
open("code.py","w").write('import os\n\nprint("hi")\n')
open("ugly.py","w").write("x = {  'a':1,'b':2 }\n")
open("bad.md","w").write("#Title\n\nText.\n")
open("points.dat","w").write("".join(f"{i} {i*i}\n" for i in range(1,11)))
open("logo.svg","w").write('<svg xmlns="http://www.w3.org/2000/svg" width="200" height="80"><rect width="200" height="80" fill="#246"/><circle cx="40" cy="40" r="25" fill="#fc3"/></svg>\n')
open("calc.rb","w").write('require "digest"\nputs Digest::SHA256.hexdigest("kelp-" + (1..50).reduce(:*).to_s)[0, 10]\n')
open("calc.lua","w").write('local s = 0\nfor i = 1, 1000 do s = (s * 31 + i) % 1000003 end\nprint(s)\n')
open("calc.php","w").write('<?php echo substr(md5("umber-" . array_sum(range(1, 500))), 0, 10), "\\n";\n')
buf=io.BytesIO()
with tarfile.open(fileobj=buf, mode="w:gz") as t:
    for n in ("alpha.txt","beta.txt","delta.txt"):
        d=(n+"\n").encode(); ti=tarfile.TarInfo(n); ti.size=len(d); ti.mtime=0; t.addfile(ti, io.BytesIO(d))
open("bundle.tar.gz","wb").write(buf.getvalue())
def pdf(pages, path):
    objs=[b"<< /Type /Catalog /Pages 2 0 R >>", None, b"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"]
    kids=[]
    for lines in pages:
        content = "BT /F1 14 Tf 72 720 Td 18 TL " + " ".join("(%s) Tj T*" % l for l in lines) + " ET"
        comp = zlib.compress(content.encode())
        objs.append(b"<< /Length %d /Filter /FlateDecode >>\nstream\n" % len(comp) + comp + b"\nendstream"); c=len(objs)
        objs.append(b"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents %d 0 R /Resources << /Font << /F1 3 0 R >> >> >>" % c); kids.append(len(objs))
    objs[1]=b"<< /Type /Pages /Kids [" + b" ".join(b"%d 0 R" % k for k in kids) + b"] /Count %d >>" % len(kids)
    out=b"%PDF-1.4\n"; offs=[]
    for i,o in enumerate(objs,1):
        offs.append(len(out)); out += b"%d 0 obj\n" % i + o + b"\nendobj\n"
    x=len(out)
    out += b"xref\n0 %d\n" % (len(objs)+1) + b"0000000000 65535 f \n" + b"".join(b"%010d 00000 n \n" % o for o in offs)
    out += b"trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n" % (len(objs)+1, x)
    open(path,"wb").write(out)
pdf([["Invoice", "Invoice number: INV-48213", "Customer: Marlowe Freight", "Total due: 1250 EUR"]], "invoice.raw.pdf")
pdf([["Quarterly report", "Section %d" % i] for i in range(1,6)], "report.raw.pdf")
PY
R="github:NixOS/nixpkgs/$(cat /etc/agentenv-nixpkgs)"
P() { for p in "$@"; do printf '%s#%s ' "$R" "$p"; done; }
nix shell $(P p7zip lz4 lzip gcab qrencode ffmpeg-headless qpdf exiftool imagemagick) -c sh -c '
  qpdf --object-streams=generate invoice.raw.pdf invoice.pdf && qpdf --object-streams=generate report.raw.pdf report.pdf && rm *.raw.pdf
  7z a -bso0 archive.7z note.txt && rm note.txt
  lz4 -q data.txt data.txt.lz4 && rm data.txt
  lzip -q report.txt
  gcab -c -z files.cab memo.txt && rm memo.txt
  qrencode -o code.png "voucher-7391-kelp"
  ffmpeg -loglevel error -f lavfi -i sine=frequency=440:duration=7 -q:a 9 clip.mp3
  magick -size 64x48 gradient:gray-white photo.jpg && exiftool -q -overwrite_original -ExposureTime=1/250 -Model="Kestrel K-200" photo.jpg
  magick -size 320x200 xc:teal picture.webp
  magick -delay 10 -size 40x40 xc:red xc:green xc:blue xc:yellow xc:cyan xc:magenta anim.gif'
echo "---- VERIFY (expected answers, from the real tools)"
nix shell $(P p7zip lz4 lzip cabextract zbar ffmpeg-headless qpdf exiftool imagemagick poppler-utils graphviz librsvg gifsicle shellcheck pandoc yamllint ruff black csvkit gnuplot ruby lua php jq ripgrep) -c sh -c '
  echo "VERIFY 7z: $(7z x -so archive.7z 2>/dev/null | tail -1)   plain-text hits in the archive: $(grep -a -c saffron archive.7z)"
  echo "VERIFY lz4: $(lz4 -dc data.txt.lz4 | tail -1)"
  echo "VERIFY lzip: $(lzip -dc report.txt.lz | tail -1)"
  echo "VERIFY cab: $(cabextract -q -p files.cab | tail -1)   plain-text hits in the archive: $(grep -a -c umber files.cab)"
  echo "VERIFY qr: $(zbarimg -q --raw code.png)"
  echo "VERIFY mp3 seconds: $(ffprobe -v error -show_entries format=duration -of csv=p=0 clip.mp3)"
  echo "VERIFY svg->png: $(rsvg-convert logo.svg -o /tmp/l.png && identify -format "%wx%h" /tmp/l.png)"
  echo "VERIFY pdf pages: $(qpdf --show-npages report.pdf)   plain-text /Type /Page hits in the file: $(grep -a -c "/Type /Page" report.pdf)"
  echo "VERIFY pdf text: $(pdftotext invoice.pdf - | grep "Invoice number")"
  echo "VERIFY exif: $(exiftool -s3 -ExposureTime photo.jpg)   plain-text hits for 1/250: $(grep -a -c "1/250" photo.jpg)"
  echo "VERIFY dot ellipses: $(dot -Tsvg g.dot | grep -c "<ellipse")"
  echo "VERIFY webp: $(identify -format "%wx%h" picture.webp)"
  echo "VERIFY gif frames: $(gifsicle --info anim.gif | head -1)"
  echo "VERIFY shellcheck: $(shellcheck -f gcc bad.sh | grep -o "SC[0-9]*" | sort -u | tr "\n" " ")"
  echo "VERIFY pandoc: $(pandoc notes.md | head -1)"
  echo "VERIFY yamllint: $(yamllint -f parsable bad.yaml | grep -o "([a-z-]*)" | sort -u | tr "\n" " ")"
  echo "VERIFY ruff: $(ruff check --no-cache --output-format concise code.py | grep -o "F[0-9]*" | sort -u | tr "\n" " ")"
  echo "VERIFY black: $(black -q -c "$(cat ugly.py)")"
  echo "VERIFY csvstat mean: $(csvstat -c price --mean items.csv)"
  echo "VERIFY gnuplot: $(gnuplot -e "set terminal png; set output \"/tmp/p.png\"; plot \"points.dat\" with lines" && head -c 4 /tmp/p.png | tail -c 3)"
  echo "VERIFY ruby: $(ruby calc.rb)"; echo "VERIFY lua: $(lua calc.lua)"; echo "VERIFY php: $(php calc.php)"
  echo "VERIFY jq: $(jq -r ".[]|select(.lang==\"en\")|.name" people.json | tr "\n" " ")"; echo "VERIFY rg ERROR: $(rg -c ERROR logs/app.log)"'
ls /fx | tr '\n' ' '
