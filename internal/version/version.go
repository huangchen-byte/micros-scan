package version

import "strings"

const defaultTag = "v1.0.6"

// Tag holds the build-time release tag injected via -ldflags "-X micros-scan/internal/version.Tag=...".
// Left uninitialized so garble -literals does not rewrite it before linking.
var Tag string

// Normalize trims whitespace and prefixes a leading "v" (replacing a single leading "v"/"V").
// It returns "" when raw contains only whitespace.
func Normalize(raw string) string {
	t := strings.TrimSpace(raw)
	if t == "" {
		return ""
	}
	if strings.HasPrefix(t, "v") || strings.HasPrefix(t, "V") {
		return "v" + t[1:]
	}
	return "v" + t
}

// Display returns the normalized release tag (always prefixed with "v").
func Display() string {
	if t := Normalize(Tag); t != "" {
		return t
	}
	return defaultTag
}
