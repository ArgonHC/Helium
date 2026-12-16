// Package version holds build information injected with -ldflags.
package version

import "strings"

// These variables are set at build time, see server/Dockerfile.
var (
	Version   = "v0.0.0-dev"
	Commit    = "unknown"
	BuildDate = "unknown"
)

// Semver returns the version without build metadata, always with a leading "v".
func Semver() string {
	v := strings.TrimSpace(Version)
	if !strings.HasPrefix(v, "v") {
		v = "v" + v
	}
	return v
}
