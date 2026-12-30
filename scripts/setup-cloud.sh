#!/bin/sh
# Install script for the Cue Codex Cloud environment (Linux amd64).
set -eu
cd /workspace/cue
export CGO_ENABLED=0
# Some Go proxy downloads redirect to a storage host outside the allowlist.
export GOPROXY='https://proxy.golang.org|direct'
unset OPENROUTER_API_KEY FAL_KEY
export PATH="$HOME/.local/bin:$PATH"
mkdir -p "$HOME/.local/bin" "$HOME/.local/lib"
root="$HOME/.local/lib/go1.26.12"
if [ ! -x "$root/bin/go" ]; then
  stage=$(mktemp -d "$HOME/.local/lib/cue-go.XXXXXXXX")
  curl -fsSL --retry 2 https://go.dev/dl/go1.26.12.linux-amd64.tar.gz -o "$stage/go.tar.gz"
  echo "625e6b3f7170876645a980a9c5813c1bba8b3182ba2d06f002b8dcbb599b9f1f  $stage/go.tar.gz" | sha256sum -c -
  tar -xzf "$stage/go.tar.gz" -C "$stage"
  mv -T "$stage/go" "$root"
  rm "$stage/go.tar.gz"
  rmdir "$stage"
fi
for tool in go gofmt; do
  dest="$HOME/.local/bin/$tool"
  if [ ! -e "$dest" ]; then ln -s "$root/bin/$tool" "$dest"; fi
done
mkdir -p /workspace/.cache/cue-go-build
if [ "$(go env GOCACHE)" != /workspace/.cache/cue-go-build ]; then
  go env -w GOCACHE=/workspace/.cache/cue-go-build
fi
if [ "$(go env GOMODCACHE)" != /workspace/.cache/cue-go-mod ]; then
  go env -w GOMODCACHE=/workspace/.cache/cue-go-mod
fi
go version | grep 'go1\.26\.12 '
version=0.3.2
if [ "$("$HOME/.local/bin/fireweed" version 2>/dev/null || true)" != "$version" ]; then
  GOBIN="$HOME/.local/bin" go install "github.com/lurkshark/fireweed@v$version"
fi
fireweed version | grep -Fx "$version"

cache=$(mktemp -d)
trap 'rm -rf "$cache"' EXIT
# modernc.org is also outside the allowlist. Recreate the two large archives
# from pinned GitLab tags and let Go check them against go.sum.
for spec in 'libc v1.77.1 9176651b0b6d3fb661a848553e5d608e47e2285e' 'sqlite v1.60.1 b122d0417c01508beb55158faedeb64a0c5bfd8a'; do
  set -- $spec
  mod="modernc.org/$1"
  if ! grep -Fq "$mod $2 h1:" go.sum || [ -f "$(go env GOMODCACHE)/cache/download/$mod/@v/$2.ziphash" ]; then continue; fi
  dir="$cache/$mod/@v"
  mkdir -p "$dir"
  git clone -q --bare --depth 1 --branch "$2" "https://gitlab.com/cznic/$1.git" "$cache/$1.git"
  test "$(git --git-dir="$cache/$1.git" rev-parse HEAD)" = "$3"
  git --git-dir="$cache/$1.git" archive --format=zip --prefix="$mod@$2/" -o "$dir/$2.zip" HEAD -- . ':(exclude)issue198' ':(exclude)licensegen' ':(exclude)vendor_libs'
  # Go module ZIPs contain files only and omit nested modules.
  zip -qd "$dir/$2.zip" '*/'
  for ext in info mod; do
    curl -fsSL --retry 2 "https://proxy.golang.org/$mod/@v/$2.$ext" -o "$dir/$2.$ext"
  done
  GOPROXY="file://$cache" go mod download "$mod@$2"
done
go mod download
go mod verify
go build -mod=readonly -o ./bin/cue .
./bin/cue help >/dev/null
