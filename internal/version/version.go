package version

import "fmt"

// Set at build time with -ldflags "-X ...".
var (
	Version = "0.1.0-dev"
	Commit  = "unknown"
	Date    = "unknown"
)

// String returns the semantic version only.
func String() string { return Version }

// Full returns version, commit and build date on one line.
func Full() string {
	return fmt.Sprintf("%s (commit %s, built %s)", Version, Commit, Date)
}
