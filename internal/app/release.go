package app

import (
	"context"
	"net/http"
	"runtime/debug"
	"strings"

	"golang.org/x/mod/semver"
)

const latestRelease = "https://api.github.com/repos/jysperm/Atoll/releases/latest"

// BuildVersion is the version of the program, which the Go toolchain takes from
// the git tag it was built at. Between releases it is one that sorts after the
// last tag, and without git it is "(devel)".
func BuildVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}

func (a *App) Version() string { return strings.TrimPrefix(a.version, "v") }

// CheckRelease asks GitHub for the latest release. Drafts and pre-releases are
// not among what it answers.
func (a *App) CheckRelease(ctx context.Context) {
	if a.cfg.DebugLocalhost || !semver.IsValid(a.version) {
		return
	}
	var release struct {
		Tag string `json:"tag_name"`
	}
	// GitHub redirects if the repository is ever renamed, which versions that
	// are already out have to follow.
	status, err := a.doJSON(withRedirects(ctx), request{url: latestRelease, accept: "application/json"}, &release)
	if err != nil || status != http.StatusOK || !semver.IsValid(release.Tag) {
		a.log.Debug("looking for a newer release", "status", status, "error", err)
		return
	}
	a.latest.Store(release.Tag)
}

// Update is the version the owner can update to, or "".
func (a *App) Update() string {
	latest, _ := a.latest.Load().(string)
	if semver.Compare(latest, a.version) <= 0 {
		return ""
	}
	return strings.TrimPrefix(latest, "v")
}
