package main

import (
	"runtime/debug"
	"strings"
)

// Injected at build time via:
//
//	-ldflags "-X main.buildCommit=<sha> -X main.buildTime=<rfc3339>"
//
// When omitted (e.g. plain `go build` or `go test`), resolveBuildInfo falls
// back to Go's embedded VCS build settings (`runtime/debug.ReadBuildInfo`).
var (
	buildCommit = ""
	buildTime   = ""
)

type buildInfo struct {
	Commit    string
	BuildTime string
}

func resolveBuildInfo() buildInfo {
	commit := strings.TrimSpace(buildCommit)
	builtAt := strings.TrimSpace(buildTime)

	if commit == "" || builtAt == "" {
		if info, ok := debug.ReadBuildInfo(); ok && info != nil {
			var rev, vcsTime, modified string
			for _, setting := range info.Settings {
				switch setting.Key {
				case "vcs.revision":
					rev = strings.TrimSpace(setting.Value)
				case "vcs.time":
					vcsTime = strings.TrimSpace(setting.Value)
				case "vcs.modified":
					modified = strings.TrimSpace(setting.Value)
				}
			}
			if commit == "" && rev != "" {
				if len(rev) > 7 {
					rev = rev[:7]
				}
				if modified == "true" {
					rev += "-dirty"
				}
				commit = rev
			}
			if builtAt == "" && vcsTime != "" {
				builtAt = vcsTime
			}
		}
	}
	if commit == "" {
		commit = "dev"
	}
	return buildInfo{
		Commit:    commit,
		BuildTime: builtAt,
	}
}
