package config

import (
	"fmt"
	"slices"
	"strings"
)

// GOOS names supported by Go 1.25. Keep the manifest vocabulary independent
// of the host so the same config can be shared across operating systems.
var operatingSystems = strings.Fields("aix android darwin dragonfly freebsd illumos ios js linux netbsd openbsd plan9 solaris wasip1 windows")

func normalizeOS(value any, source string) ([]string, error) {
	items, err := normalizeList(value, "os", source)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, item := range items {
		name := strings.TrimSpace(item)
		if !slices.Contains(operatingSystems, name) {
			return nil, fmt.Errorf("%s: unsupported os %q in %s (supported: %s; macOS uses darwin)", Prog, name, source, strings.Join(operatingSystems, ", "))
		}
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out, nil
}

// MatchesOS reports whether an entry is enabled on goos (normally
// runtime.GOOS). An omitted or empty allowlist enables every operating system.
// This gate applies to global and inline entries as well as selected entries.
func MatchesOS(allowed []string, goos string) bool {
	return len(allowed) == 0 || slices.Contains(allowed, goos)
}
