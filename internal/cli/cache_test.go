package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yanickxia/agent-env/internal/testutil"
)

func TestCacheUpdateCommand(t *testing.T) {
	dir := t.TempDir()
	stub := filepath.Join(dir, "stub")
	if err := os.Mkdir(stub, 0o755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "git.log")
	writeStub(t, filepath.Join(stub, "npx"), testutil.NpxStub("exit 0\n"))
	writeStub(t, filepath.Join(stub, "git"), "#!/bin/sh\n[ \"$1\" = clone ] || exit 1\nprintf '%s\\n' \"$*\" >> \"$GIT_LOG\"\nfor target do :; done\n/bin/mkdir -p \"$target/.git\"\n")
	t.Setenv("PATH", stub+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GIT_LOG", log)
	t.Setenv("AGENT_ENV_CACHE_DIR", filepath.Join(dir, "cache"))
	run := func(args ...string) (string, error) {
		t.Helper()
		root := newRootCmd()
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetArgs(args)
		err := root.Execute()
		return out.String(), err
	}
	if out, err := run("cache", "update"); err != nil || !strings.Contains(out, "nothing to update") {
		t.Fatalf("empty cache: %s %v", out, err)
	}
	if _, err := run("cache", "update", "owner/one", "https://github.com/owner/one.git", "owner/two"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(log)
	if strings.Count(string(data), "\n") != 2 {
		t.Fatalf("explicit updates did not dedupe upstreams: %s", data)
	}
	if _, err := run("cache", "update", "--dry-run"); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(log)
	if string(after) != string(data) {
		t.Fatal("dry-run downloaded sources")
	}
	if _, err := run("cache", "update"); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(log)
	if strings.Count(string(data), "\n") != 4 {
		t.Fatalf("no-argument update missed cached sources: %s", data)
	}
	if out, err := run("cache", "update", dir); err != nil || !strings.Contains(out, "not cached") {
		t.Fatalf("local update: %s %v", out, err)
	}
	// Existing binary self-update still has its original --version interface.
	root := newRootCmd()
	update, _, err := root.Find([]string{"update"})
	if err != nil || update.Flags().Lookup("version") == nil {
		t.Fatal("cache command changed binary update")
	}
}
