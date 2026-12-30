# Releasing Cue

[Release](../.github/workflows/release.yml) runs Go tests and vet on Linux. GoReleaser builds Linux and macOS archives on Linux. Only the Homebrew bottle jobs use macOS runners. Pull requests and pushes to `main` build a snapshot without publishing. A stable `vMAJOR.MINOR.PATCH` tag sets the version for the archives and Homebrew formula. Cue has no separate version file.

## One-time setup

1. In [Cue's Actions secrets](https://github.com/lurkshark/cue/settings/secrets/actions), set `HOMEBREW_TAP_TOKEN` to a fine-grained GitHub token restricted to [lurkshark/homebrew-tap](https://github.com/lurkshark/homebrew-tap) with **Contents** set to **Read and write**. Its owner must be able to push to the tap's `main` branch. The preflight checks that the token can read the branch. Only the final push exercises write access.
2. Enable GitHub Actions for Cue and allow the publishing jobs to use `contents: write`. Cue's built-in `GITHUB_TOKEN` publishes the release assets. Keep releases public so Homebrew can download them. The workflow adds bottles after creating the release, so it requires mutable releases.
3. Restrict who can push `v*` tags and run release workflows. The bottle jobs execute the Ruby formula attached to the release.

## Test without publishing

Run from the repository root with Go from `go.mod`, GoReleaser 2.20.1, Python 3 and Ruby installed.

```sh
export CGO_ENABLED=0
unset OPENROUTER_API_KEY FAL_KEY
go vet ./...
go test -count=1 ./...
python3 -B scripts/test_homebrew.py
goreleaser check
goreleaser release --snapshot --clean --skip=publish
python3 scripts/homebrew.py dist > dist/cue.rb
ruby -c dist/cue.rb
```

GoReleaser replaces the ignored `dist/` directory. It packages a source archive from the committed tree and four binary archives containing `cue`, README and license. The [formula generator](../scripts/homebrew.py) checks each binary archive against `cue_checksums.txt` before writing its platform URL and SHA-256. Snapshot URLs are for inspection only.

## Publish

After the checks pass on the reviewed commit on `main`, choose a new version and push its tag. For example, for version 0.1.0 run

```sh
git tag -a v0.1.0 -m "Release v0.1.0"
git push origin v0.1.0
```

Watch [Release](https://github.com/lurkshark/cue/actions/workflows/release.yml) through the tap update. GitHub first publishes the archives, checksums and `cue.rb`. [Homebrew bottles](../.github/workflows/homebrew-bottles.yml) then installs the matching archive on Intel and ARM64 runners for macOS and Linux. Each runner creates a bottle, reinstalls from it, checks the receipt and runs the formula's offline project test. Once all four pass, the workflow uploads the bottles and `cue-bottled.rb` and commits that formula as `Formula/cue.rb` in the tap.

Verify on a machine without the CUE configuration language installed. Use the full formula name to select this tap.

```sh
brew update
brew install lurkshark/tap/cue
brew test lurkshark/tap/cue
cue help
```

For an existing installation, use `brew upgrade lurkshark/tap/cue` after updating.

## Recovery

If publication succeeded but bottling or the tap push failed, fix the cause and rerun the failed jobs. A retry compares existing assets byte for byte and stops on a mismatch. The tap job reuses the published bottled formula, skips identical content and leaves newer tap versions in place. Keep published tags and archives intact.

To add bottles to a release that already contains the original `cue.rb` and binary archives, run the following with the published tag.

```sh
gh workflow run homebrew-bottles.yml --ref main -f tag=v0.1.0
```
