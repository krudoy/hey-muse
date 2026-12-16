//go:build !dot && !spot

package update

// releases is where this fork's releases are published: the device follows its own fork, not
// upstream's, so a stock upstream build is never offered beside this fork's changes. Nothing is
// offered until this repository publishes a release, and a release installs only with a manifest
// signed by the release key (trust.go).
const releases = "https://github.com/krudoy/hey-muse/releases"
