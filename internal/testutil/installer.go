// Package testutil provides offline installer fixtures for integration tests.
package testutil

import "strings"

// NpxStub simulates cache population separately from the tested project/global
// installer behavior supplied by body. It never accesses a remote repository.
func NpxStub(body string) string {
	return `#!/bin/sh
case "$PWD" in
  */.stage-*/install)
    printf '%s\n' "$*" >> "${GIT_LOG:-/dev/null}"
    /bin/mkdir -p .agents/skills/test-skill
    printf '%s\n' 'test skill' > .agents/skills/test-skill/SKILL.md
    exit 0
    ;;
esac
` + strings.TrimPrefix(body, "#!/bin/sh\n")
}
