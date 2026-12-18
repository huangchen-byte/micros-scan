package version

import "strings"

const defaultTag = "v1.0.2"

// Tag holds the build-time release tag injected via -ldflags "-X micros-scan/internal/version.Tag=...".
// Left uninitialized so garble -literals does not rewrite it before linking.
var Tag string

// Display returns the normalized release tag (always prefixed with "v").
func Display() string {
	t := strings.TrimSpace(Tag)
	if t == "" {
		t = defaultTag
	}
	if strings.HasPrefix(t, "v") || strings.HasPrefix(t, "V") {
		return "v" + t[1:]
	}
	return "v" + t
}
