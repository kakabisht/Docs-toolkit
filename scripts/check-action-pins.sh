#!/usr/bin/env bash
# Checks that each action pinned to a commit SHA in action.yml or
# .github/workflows is pinned
# to the commit of the version its comment names:
#   uses: owner/repo@<40-character SHA> # v1.2.3
# A pin that doesn't match, or has no version comment, is reported with its file
# and line, and the script exits 1. Needs gh, with GH_TOKEN set in CI.
set -euo pipefail
shopt -s nullglob

files=(action.yml .github/workflows/*.yml .github/workflows/*.yaml)
pin='uses:[[:space:]]*([^@[:space:]]+)@([0-9a-f]{40})([[:space:]]*#[[:space:]]*([^[:space:]]+))?'
status=0
checked=0

for file in "${files[@]}"; do
  lineno=0
  while IFS= read -r text || [[ -n $text ]]; do
    lineno=$((lineno + 1))
    [[ $text =~ $pin ]] || continue
    action=${BASH_REMATCH[1]} sha=${BASH_REMATCH[2]} version=${BASH_REMATCH[4]:-}
    checked=$((checked + 1))
    if [[ -z $version ]]; then
      echo "$file:$lineno: $action@$sha has no version comment"
      status=1
      continue
    fi
    repo=$(cut -d/ -f1-2 <<<"$action")
    want=$(gh api "repos/$repo/commits/$version" --jq .sha 2>/dev/null || true)
    if [[ $want != "$sha" ]]; then
      echo "$file:$lineno: $action is pinned to $sha, but $version is ${want:-not found}"
      status=1
    fi
  done <"$file"
done

echo "checked $checked pinned actions"
exit "$status"
