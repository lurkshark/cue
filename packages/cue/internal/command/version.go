package command

import (
	"regexp"
	"runtime"
	"runtime/debug"
)

var stableReleaseTag = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

type versionReport struct {
	Product string `json:"product"`
	Version string `json:"version"`
	Build   string `json:"build"`
	Commit  string `json:"commit,omitempty"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
}

func executableVersion() versionReport {
	report := versionReport{
		Product: "lurkshark/cue",
		Version: "unknown",
		Build:   "development",
		OS:      runtime.GOOS,
		Arch:    runtime.GOARCH,
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return report
	}
	if info.Main.Version != "" && info.Main.Version != "(devel)" {
		report.Version = info.Main.Version
	}
	modified := false
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			report.Commit = setting.Value
		case "vcs.modified":
			modified = setting.Value == "true"
		}
	}
	if !modified && stableReleaseTag.MatchString(report.Version) {
		report.Build = "release"
	}
	return report
}
