// Package version exposes build metadata injected through -ldflags.
package version

import "fmt"

var (
	// Version is the semantic version of the build.
	Version = "dev"
	// Commit is the git revision of the build.
	Commit = "unknown"
	// Date is the build timestamp in RFC3339 form.
	Date = "unknown"
)

// String renders a human readable one-line version string.
func String() string {
	return fmt.Sprintf("runnerdeck %s (commit %s, built %s)", Version, Commit, Date)
}
