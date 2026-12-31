package cli

import "runtime/debug"

// version returns the version Go recorded in the binary: the tag it was built
// or installed from, or else one derived from the commit.
func version() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "unknown"
}
