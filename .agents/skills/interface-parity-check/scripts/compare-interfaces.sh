#!/usr/bin/env bash
# Lists where the CLI and the desktop app may differ. Each line is a question to
# answer by reading the code, not a finding.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)/harness"
cli=(cmd/muxon internal/ui)
desktop=(desktop)

code() { grep -r --include='*.go' --exclude='*_test.go' "$@" || true; }
uses() { code -lE "$@" | wc -l | tr -d ' '; }

only_in_one() {
  local name=$1 pattern=$2 in_cli in_desktop
  in_cli=$(uses "$pattern" "${cli[@]}")
  in_desktop=$(uses "$pattern" "${desktop[@]}")
  if [[ $in_cli -eq 0 || $in_desktop -eq 0 ]]; then
    printf '%-22s cli=%s desktop=%s\n' "$name" "$in_cli" "$in_desktop"
  fi
}

# Without GOWORK=off, go doc rewrites go.work.sum.
functions=$(GOWORK=off go doc -all ./internal/app | sed -nE 's/^func (\([^)]*\) )?([A-Z][A-Za-z0-9]*).*/\2/p' | sort -u)
events=$(grep -hoE '^func \([A-Z][A-Za-z0-9]*\) sessionEvent' internal/app/*.go | sed -E 's/.*\(([A-Za-z0-9]*)\).*/\1/' | sort -u)
if [[ -z $functions || -z $events ]]; then
  echo "found no functions or events in internal/app: update this script" >&2
  exit 1
fi

echo "== Functions of internal/app that an interface does not name (files that use them)"
for name in $functions; do only_in_one "$name" "\.$name\b"; done

echo
echo "== Session events that an interface does not name"
for name in $events; do only_in_one "$name" "app\.$name\b"; done

echo
echo "== Texts written in both interfaces"
texts() { code -hoE '"[^"]{12,}"' "$@" | sed -E 's/\\n//g' | grep -vE '^"[A-Za-z0-9./_-]+"$' | sort -u; }
comm -12 <(texts "${cli[@]}") <(texts "${desktop[@]}")

echo
echo "== Engine functions that an interface calls without internal/app"
code -lE '/harness/internal/' "${cli[@]}" "${desktop[@]}" | sort | while read -r file; do
  grep -oE '/harness/internal/[a-z/]+"' "$file" | sed -E 's/.*internal\/(.*)"/\1/' | while read -r package; do
    case $package in app | ui/* | eval | provider/scripted | provider/replay) continue ;; esac
    { grep -oE "(^|[^.[:alnum:]_])${package##*/}\.[A-Z][A-Za-z0-9]*\(" "$file" || true; } | sed -E "s|^[^a-z]*(.*)\($|$file: \1|" | sort -u
  done
done

echo
echo "== Engine codes that an interface interprets"
code -nE 'case "[a-z]+(\.[a-z_]+)+"|\.(Name|Type|Reason|State) [!=]= "[a-z]' "${cli[@]}" "${desktop[@]}"

echo
echo "== Places that start a goal"
code -nE 'director\.Run\(|app\.(NewSession|Open)\b' cmd internal desktop
