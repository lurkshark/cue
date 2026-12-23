#!/bin/sh
# Run from the repository root after the entire queue. Never starts a worker.
set -eu
fail() { echo "Parity check failed. $*" >&2; exit 1; }
# Match Fireweed's remote-first lookup. Pin the merge of the two identical
# setup trees so neither setup commit nor any rebuild phase can cross the boundary.
branch=dev/cue-rebuild-base
base=refs/remotes/origin/$branch
git show-ref --verify --quiet "$base" || base="refs/heads/$branch"
test "$(git rev-parse --verify --quiet "$base")" = 66e91c1b874c503628775ec2db399d39c558674f ||
    fail "Fetch origin/$branch and verify it still points to the original setup merge."
git merge-base --is-ancestor "$base" HEAD || fail "Fetch the complete history of the rebuild branch."
test -z "$(git status --porcelain)" || fail "Finish or recover the active phase first."
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export CGO_ENABLED=0 LC_ALL=C
unset OPENROUTER_API_KEY FAL_KEY
fireweed check
git ls-tree -r --name-only "$base" -- changes > "$work/plan"
test "$(wc -l < "$work/plan")" -eq 86 || fail "Expected the original 86 changes on $base."
for file in changes/[0-9]*.md; do
    test ! -f "$file" || fail "Still pending, starting with $file."
done
while IFS= read -r path; do
    archive="changes/archive/$(basename "$path")"
    git ls-files --error-unmatch "$archive" >/dev/null || fail "Missing $archive."
    grep -qx 'phase: applied' "$archive" || fail "$archive was not applied."
    git show "$base:$path" >> "$work/original"
done < "$work/plan"
# Compare the authored obligations independent of late-assigned IDs and line wrapping.
clauses() {
    awk '/^### (new:|CUE-[0-9])/ { if (line) print line; line=""; body=1; next }
         /^#/ { body=0 }
         body && NF { line=line " " $0 }
         END { if (line) print line }' "$1" | awk '{$1=$1; print}' | LC_ALL=C sort
}
clauses "$work/original" > "$work/required"
clauses packages/cue/SPEC.md > "$work/active"
required_count=$(grep -c '^### new:' "$work/original")
test "$required_count" -gt 0 || fail "No requirements on $base."
test "$(grep -c '^### CUE-[0-9]' packages/cue/SPEC.md)" -ge "$required_count" || fail "Missing active spec IDs."
comm -23 "$work/required" "$work/active" > "$work/missing"
if test -s "$work/missing"; then
    head -3 "$work/missing" >&2
    fail "Original requirements missing from the active specification."
fi
fireweed coverage cue
fireweed ci "$base..HEAD"
go vet ./...
go test -count=1 ./...
go build -o "$work/cue" .
GOOS=linux GOARCH=amd64 go build -o "$work/cue-linux" .
exe="$work/cue"
"$exe" help
"$exe" init "$work/play"
"$exe" --project "$work/play" import source testdata/radio/source.txt --id story
"$exe" probe testdata/radio/relay.mp3
"$exe" analyze testdata/radio/relay.wav
"$exe" listen testdata/radio/relay.wav 400 1700 --stereo --out "$work/playback.wav"
test -s "$work/playback.wav" || fail "No playback audio."
mkdir "$work/play/room"
(
    cd "$work/play/room"
    "$exe" next
    "$exe" eval 'project.revision'
    echo 'report(project.revision)' | "$exe" run -
)
echo "Offline rebuild checks passed. Live providers and artistic approval remain separate."
