// Package version holds the agent's build version.
//
// Version is set at build time:
//
//	go build -ldflags "-X github.com/deckOfManyStrings/SCTESELECT/agent/internal/version.Version=v0.1.0" ./cmd/agent
package version

import (
	"fmt"
	"runtime"
)

// Version is the agent release version. It is "dev" for local builds.
var Version = "dev"

// String returns a one-line description of the build.
func String() string {
	return Format(Version, runtime.Version(), runtime.GOOS, runtime.GOARCH)
}

// Format builds the version line from its parts.
func Format(version, goVersion, goos, goarch string) string {
	if version == "" {
		version = "dev"
	}
	return fmt.Sprintf("scte-agent %s (%s, %s/%s)", version, goVersion, goos, goarch)
}
