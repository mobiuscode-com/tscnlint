#!/usr/bin/env bash
# Optional cross-check against a real Godot (M4): for every fixture where Godot
# reports a problem, tscnlint must report at least one error.
#   GODOT=/path/to/godot tools/crosscheck.sh [fixture-dir...]
set -u
GODOT=${GODOT:-godot}
HERE=$(cd "$(dirname "$0")/.." && pwd)
BIN=${TSCNLINT:-$HERE/bin/tscnlint}
[ -x "$BIN" ] || { echo "build tscnlint first (make build)" >&2; exit 2; }
command -v "$GODOT" >/dev/null || { echo "godot not found; set GODOT=" >&2; exit 2; }
dirs=("$@"); [ ${#dirs[@]} -gt 0 ] || dirs=("$HERE"/testdata/rules/*/)
bad=0
for d in "${dirs[@]}"; do
  name=$(basename "$d")
  out=$("$GODOT" --headless --path "$d" --script "$HERE/tools/load_all.gd" 2>&1)
  # fixtures use empty placeholder assets that Godot never imported; ignore that noise
  noise=$(while IFS= read -r l; do
    [[ $l == *"No loader found"* ]] && continue
    if [[ $l =~ non-existent\ resource\ at:\ res://([^[:space:]]+)\.$ ]] && [ -e "$d/${BASH_REMATCH[1]}" ]; then continue; fi
    printf '%s\n' "$l"
  done <<<"$out")
  if grep -q 'TSCNLINT_LOADFAIL\|ERROR' <<<"$noise"; then
    if "$BIN" --root "$d" >/dev/null 2>&1; then
      echo "MISS  $name: Godot reports a problem, tscnlint reports no error"; bad=1
    else
      echo "ok    $name"
    fi
  else
    echo "skip  $name: Godot loads it without complaint"
  fi
done
exit $bad
