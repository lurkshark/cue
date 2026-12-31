package evals_test

import (
	"bytes"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

func Test_CUE_325_VersionFormsReturnTheSameObject(t *testing.T) {
	t.Chdir(t.TempDir())
	result := runOfflineVersionCommand(t, "version")
	assertEquivalentWorkflowResults(t, result, runOfflineVersionCommand(t, "--version"))
	var got struct {
		Product, Version, Build, OS, Arch string
	}
	requireOK(t, json.Unmarshal(result.body, &got))
	if got.Product != "lurkshark/cue" || strings.TrimSpace(got.Version) == "" || got.Build != "development" || got.OS != runtime.GOOS || got.Arch != runtime.GOARCH {
		t.Errorf("a development invocation must identify the product, version and platform, got %s", result.body)
	}
}

func Test_CUE_326_VersionComesFromTheBuiltExecutable(t *testing.T) {
	root, err := filepath.Abs("../../..")
	requireOK(t, err)
	source := t.TempDir()
	for _, name := range []string{"main.go", "go.mod", "go.sum"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		requireOK(t, err)
		requireOK(t, os.WriteFile(filepath.Join(source, name), data, 0o600))
	}
	requireOK(t, os.CopyFS(filepath.Join(source, "packages"), os.DirFS(filepath.Join(root, "packages"))))
	versionGit(t, source, "init", "--quiet")
	versionGit(t, source, "add", ".")
	versionGit(t, source, "commit", "--quiet", "-m", "Build fixture")
	versionGit(t, source, "tag", "v0.9.9")
	stableCommit := versionGit(t, source, "rev-parse", "HEAD")

	outside := t.TempDir()
	unrelated := t.TempDir()
	versionGit(t, unrelated, "init", "--quiet")
	versionGit(t, unrelated, "commit", "--quiet", "--allow-empty", "-m", "Unrelated caller repository")
	versionGit(t, unrelated, "tag", "v1.8.7")

	checkBuild := func(name, vcs, build, version, commit string) {
		t.Run(name, func(t *testing.T) {
			binary := buildVersionExecutable(t, source, vcs)
			info, err := buildinfo.ReadFile(binary)
			requireOK(t, err)
			switch version {
			case "unknown":
				if info.Main.Version != "" && info.Main.Version != "(devel)" {
					t.Fatalf("fixture must have no Go version, got %q", info.Main.Version)
				}
			case "":
				if info.Main.Version == "" || info.Main.Version == "(devel)" || info.Main.Version == "v0.9.9" {
					t.Fatalf("fixture must record a distinct development version, got %q", info.Main.Version)
				}
				version = info.Main.Version
			default:
				if info.Main.Version != version {
					t.Fatalf("fixture must record %q, got %q", version, info.Main.Version)
				}
			}

			for _, dir := range []string{outside, unrelated} {
				word := runVersionExecutable(t, binary, dir, "version")
				flag := runVersionExecutable(t, binary, dir, "--version")
				assertEquivalentWorkflowResults(t, word, flag)
				var got struct {
					Product, Version, Build, Commit, OS, Arch string
				}
				requireOK(t, json.Unmarshal(word.body, &got))
				if got.Product != "lurkshark/cue" || got.Version != version || got.Build != build || got.Commit != commit || got.OS != runtime.GOOS || got.Arch != runtime.GOARCH {
					t.Errorf("from %q, want %s %s with commit %q for %s/%s, got %s", dir, build, version, commit, runtime.GOOS, runtime.GOARCH, word.body)
				}
			}
		})
	}

	checkBuild("stable tag", "true", "release", "v0.9.9", stableCommit)
	mainPath := filepath.Join(source, "main.go")
	main, err := os.ReadFile(mainPath)
	requireOK(t, err)
	requireOK(t, os.WriteFile(mainPath, append(main, []byte("\n// Local source edit.\n")...), 0o600))
	checkBuild("dirty stable tag", "true", "development", "", stableCommit)
	versionGit(t, source, "add", "main.go")
	versionGit(t, source, "commit", "--quiet", "-m", "Development edit")
	developmentCommit := versionGit(t, source, "rev-parse", "HEAD")
	checkBuild("untagged commit", "true", "development", "", developmentCommit)
	// Go caches pseudo-versions by commit, so tag a separate revision before building it.
	versionGit(t, source, "commit", "--quiet", "--allow-empty", "-m", "Prerelease fixture")
	versionGit(t, source, "tag", "v0.9.10-rc.1")
	checkBuild("prerelease tag", "true", "development", "v0.9.10-rc.1", versionGit(t, source, "rev-parse", "HEAD"))
	checkBuild("unstamped build", "false", "development", "unknown", "")
}

func Test_CUE_327_VersionWorksWithoutProjectCredentialsNetworkOrWrites(t *testing.T) {
	outside, broken := t.TempDir(), t.TempDir()
	marker := filepath.Join(broken, projectMarker)
	requireOK(t, os.MkdirAll(filepath.Dir(marker), 0o700))
	requireOK(t, os.WriteFile(marker, []byte("{broken"), 0o400))

	for _, caller := range []struct{ name, dir, nextError string }{
		{"outside project", outside, "NO_PROJECT"},
		{"broken project", broken, "INVALID_PROJECT"},
	} {
		t.Run(caller.name, func(t *testing.T) {
			t.Chdir(caller.dir)
			assertFailure(t, caller.nextError, "next")
			if caller.dir == broken {
				makeVersionDirReadOnly(t, filepath.Dir(marker))
			}
			makeVersionDirReadOnly(t, caller.dir)
			before := snapshotTree(t, caller.dir)
			assertEquivalentWorkflowResults(t, runOfflineVersionCommand(t, "version"), runOfflineVersionCommand(t, "--version"))
			for _, form := range []string{"version", "--version"} {
				for _, extra := range [][]string{{"unexpected"}, {"--extra"}, {"unexpected", "--help"}} {
					args := append([]string{form}, extra...)
					result := runOfflineVersionCommand(t, args...)
					if result.status == 0 || result.Error.Code != "USAGE" {
						t.Errorf("cue %q must fail with USAGE, got status %d and %s", args, result.status, result.body)
					}
				}
			}
			assertTree(t, caller.dir, before)
		})
	}
}

func Test_CUE_328_HelpExplainsHowToIdentifyTheInstalledCue(t *testing.T) {
	t.Chdir(t.TempDir())
	root := runCommand(t, "--help")
	var help struct{ Topics []string }
	requireOK(t, json.Unmarshal(root.body, &help))
	if root.status != 0 || !slices.Contains(help.Topics, "version") {
		t.Error("root help must list the version topic")
	}
	topic := runCommand(t, "help", "version")
	assertEquivalentWorkflowResults(t, topic, runCommand(t, "version", "--help"))
	for _, pattern := range []string{
		`(?i)\b(?:command\s+-v|type(?:\s+-[a-z]+)?|which|where(?:\.exe)?|Get-Command)\s+cue\b`,
		`(?i)\bproduct\b[^.]*\bCUE (?:configuration )?language\b|\bCUE (?:configuration )?language\b[^.]*\bproduct\b`,
		`(?i)\b(?:does\s+not|doesn['’]t|cannot|can['’]t|will\s+not|never|no|without)\b[^.]*\b(?:newer|latest|updates?|up.to.date)\b`,
	} {
		assertWorkflowGuidance(t, topic.body, pattern)
	}
}

func runOfflineVersionCommand(t *testing.T, args ...string) commandResult {
	t.Helper()
	var stdout, stderr bytes.Buffer
	transport := priceTransport(func(req *http.Request) (*http.Response, error) {
		t.Errorf("cue %q attempted a network request to %s", args, req.URL.Redacted())
		return nil, errors.New("offline version eval")
	})
	status := cue.RunWith(args, strings.NewReader(""), &stdout, &stderr, func(string) string { return "" }, time.Now, transport)
	return decodePlaybackResult(t, status, stdout.Bytes(), stderr.Bytes())
}

func makeVersionDirReadOnly(t *testing.T, dir string) {
	t.Helper()
	requireOK(t, os.Chmod(dir, 0o555))
	t.Cleanup(func() { requireOK(t, os.Chmod(dir, 0o700)) })
}

func versionGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-c", "user.name=Cue Eval", "-c", "user.email=eval@example.invalid"}, args...)...)
	cmd.Dir = dir
	cmd.Env = versionFixtureEnv()
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %q in version fixture: %v\n%s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}

func buildVersionExecutable(t *testing.T, source, vcs string) string {
	t.Helper()
	name := "cue"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binary := filepath.Join(t.TempDir(), name)
	cmd := exec.CommandContext(t.Context(), "go", "build", "-mod=readonly", "-buildvcs="+vcs, "-o", binary, ".")
	cmd.Dir = source
	cmd.Env = append(versionFixtureEnv(), "CGO_ENABLED=0", "GOTOOLCHAIN=local", "GOWORK=off", "GOFLAGS=", "GOPROXY=off", "GOSUMDB=off", "GONOPROXY=none")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building the offline Cue executable: %v\n%s", err, output)
	}
	return binary
}

func runVersionExecutable(t *testing.T, binary, dir, form string) commandResult {
	t.Helper()
	var stderr bytes.Buffer
	cmd := exec.CommandContext(t.Context(), binary, form)
	cmd.Dir = dir
	cmd.Env = append(versionFixtureEnv(), "HTTP_PROXY=http://127.0.0.1:0", "HTTPS_PROXY=http://127.0.0.1:0", "NO_PROXY=")
	cmd.Stderr = &stderr
	stdout, err := cmd.Output()
	status := 0
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		status = exit.ExitCode()
	} else {
		requireOK(t, err)
	}
	return decodePlaybackResult(t, status, stdout, stderr.Bytes())
}

func versionFixtureEnv() []string {
	env := slices.DeleteFunc(os.Environ(), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return strings.HasPrefix(name, "GIT_") || name == "OPENROUTER_API_KEY" || name == "FAL_KEY"
	})
	return append(env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
}
