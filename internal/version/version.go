// Package version exposes build metadata stamped in at link time.
package version

// These are set with -ldflags "-X github.com/forhad-h/haytham-platform/internal/version.Version=...".
var (
	Version = "dev"
	Commit  = "none"
)

// String returns a human-readable version string.
func String() string {
	return Version + " (" + Commit + ")"
}
