# What "undo one install" leaves behind when done the usual way: apt-get install X, later apt-get remove X.
export DEBIAN_FRONTEND=noninteractive; apt-get update -qq >/dev/null 2>&1
pk() { dpkg-query -W -f='${db:Status-Abbrev}${Package}\n' | grep '^ii' | sort; }   # fully installed packages only
apt-get install -y -qq jq >/dev/null 2>&1    # another tool that must keep working
printf '%-16s %-10s %-14s %-12s %-22s %-24s\n' package command "came with it" "tool gone" "other tool still works" "packages left behind"
for spec in graphviz:dot poppler-utils:pdftotext p7zip-full:7z yamllint:yamllint csvkit:csvstat ripgrep:rg; do
  p=${spec%%:*}; c=${spec##*:}
  pk > /tmp/before; apt-get install -y -qq "$p" >/dev/null 2>&1; pk > /tmp/with
  n=$(comm -13 /tmp/before /tmp/with | wc -l)
  apt-get remove -y -qq "$p" >/dev/null 2>&1; pk > /tmp/after; hash -r
  left=$(comm -13 /tmp/before /tmp/after | wc -l)
  gone=$(command -v "$c" >/dev/null && echo NO || echo yes); other=$(jq --version >/dev/null 2>&1 && echo yes || echo NO)
  printf '%-16s %-10s %-14s %-12s %-22s %-24s\n' "$p" "$c" "$n" "$gone" "$other" "$left of $n"
  apt-get autoremove -y -qq >/dev/null 2>&1; pk > /tmp/auto
  echo "                 after an extra 'apt-get autoremove': $(comm -13 /tmp/before /tmp/auto | wc -l) left"
done
