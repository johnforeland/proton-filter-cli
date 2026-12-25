#!/usr/bin/env bash
# Prints the release text for a git range: the descriptions of the pull requests
# merged in it. Needs gh, jq, GH_TOKEN and GITHUB_REPOSITORY (owner/name).
set -euo pipefail

range=${1:?usage: release-notes.sh <range>}
repo=${GITHUB_REPOSITORY:?}

commits=$(git log --reverse --format=%H "$range")
# A second tag on the same commit has nothing new: describe that commit again.
[ -n "$commits" ] || commits=$(git rev-parse HEAD)

bullets="" sections="" count=0
for sha in $commits; do
  pr=$(gh api "repos/$repo/commits/$sha/pulls" |
    jq -c --arg sha "$sha" '[.[] | select(.merged_at != null and .merge_commit_sha == $sha)][0] // empty')

  # Dependabot's descriptions are very long, so its commit subject is used.
  body=""
  if [ -n "$pr" ]; then
    body=$(jq -r 'if .user.login == "dependabot[bot]" then ""
      else (.body // "") | gsub("\r"; "") | split("\n")
        | map(select(startswith("🤖 Generated with") | not))
        | join("\n") | sub("\\s+$"; "")
      end' <<<"$pr")
  fi

  count=$((count + 1))
  if [ -n "$body" ]; then
    title=$(jq -r .title <<<"$pr")
    sections+="### $title"$'\n\n'"$body"$'\n\n'
    single=$body
  else
    bullets+="- $(git log -1 --format=%s "$sha")"$'\n'
    single="- $(git log -1 --format=%s "$sha")"
  fi
done

# One change needs no heading. Loose bullets go first, above any heading.
if [ "$count" -eq 1 ]; then
  printf '%s\n' "$single"
else
  if [ -n "$bullets" ]; then printf '%s\n' "$bullets"; fi
  printf '%s' "$sections"
fi
