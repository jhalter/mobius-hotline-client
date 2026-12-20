package internal

import (
	"runtime/debug"
	"strings"
)

// Version is the client's version, set by main before the model is built.
var Version = "dev"

// ResolveVersion returns the version stamped in by the release build, or,
// for a plain build, the module version that go install records. Anything
// else is a development build.
func ResolveVersion(stamped string, buildInfo func() (*debug.BuildInfo, bool)) string {
	if stamped != "" && stamped != "dev" {
		return stamped
	}
	if info, ok := buildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

// versionLabel is how the home screen names this build, such as
// "Mobius v0.4.1" or "Mobius dev build".
func versionLabel(version string) string {
	switch {
	case version == "" || version == "dev":
		return "Mobius dev build"
	case strings.HasPrefix(version, "v"):
		return "Mobius " + version
	default:
		return "Mobius v" + version
	}
}
