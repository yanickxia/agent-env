package sourcecache

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLegacyCacheMigratesLocallyAndRemovesHistory(t *testing.T) {
	repo, s, cache := makeRepo(t)
	entry := cache.entry(s)
	old := filepath.Join(entry, "snapshots", "rev-existing", "content")
	if err := copyFixture(repo, old); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(old, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(entry, "snapshots", "rev-obsolete", "content", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(Snapshot{Source: s, Revision: "rev-existing"})
	if err := os.WriteFile(filepath.Join(entry, "current.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(repo, repo+"-offline"); err != nil {
		t.Fatal(err)
	}
	// Keep only the fake installer on PATH. Migration cannot call git or access
	// the now-unavailable upstream repository.
	t.Setenv("PATH", strings.Split(os.Getenv("PATH"), string(os.PathListSeparator))[0])
	if err := cache.Clean(); err != nil {
		t.Fatal(err)
	}
	snap, ok, err := cache.Lookup(s)
	if err != nil || !ok || snap.Legacy || content(t, snap) != "one" {
		t.Fatalf("migration: found=%v err=%v %+v", ok, err, snap)
	}
	assertOnlyCurrent(t, entry)
	if _, err := os.Stat(filepath.Join(entry, "current.json")); !os.IsNotExist(err) {
		t.Fatal("legacy metadata retained")
	}
	if !MatchesPath(s.String(), old) {
		t.Fatal("prune lost legacy lock ownership after cleanup")
	}
}

func TestInstallerLeaseBlocksUpdateAndOldCopyIsDeleted(t *testing.T) {
	repo, s, cache := makeRepo(t)
	lease, err := cache.Acquire(s, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	oldTarget, _ := os.Readlink(lease.Path)
	commit(t, repo, "two")
	finished := make(chan error, 1)
	go func() { _, err := cache.Ensure(s, nil, true); finished <- err }()
	select {
	case err := <-finished:
		t.Fatalf("update ignored active installation: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if content(t, lease) != "one" {
		t.Fatal("update changed files being read by installer")
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("update did not proceed after installation finished")
	}
	snap, ok, err := cache.Lookup(s)
	if err != nil || !ok || content(t, snap) != "two" {
		t.Fatalf("updated cache: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cache.entry(s), oldTarget)); !os.IsNotExist(err) {
		t.Fatal("old cache content was not deleted")
	}
	assertOnlyCurrent(t, cache.entry(s))
}

func TestCleanRemovesInterruptedStagesAndPreservesActiveSkills(t *testing.T) {
	_, s, cache := makeRepo(t)
	first, err := cache.Ensure(s, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	entry := cache.entry(s)
	for _, dir := range []string{".stage-interrupted/tmp/skills-clone/.git", ".data-obsolete/.git", "snapshots/rev-old/content/.git"} {
		if err := os.MkdirAll(filepath.Join(entry, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	unpublished := filepath.Join(cache.Root, "sources", "unpublished")
	if err := os.MkdirAll(filepath.Join(unpublished, "snapshots", "rev-aborted", "content", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(unpublished, ".stage-aborted", "tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := cache.Clean(); err != nil {
		t.Fatal(err)
	}
	hit, ok, err := cache.Lookup(s)
	if err != nil || !ok || hit.Revision != first.Revision || content(t, hit) != "one" {
		t.Fatalf("cleanup changed active cache: %v", err)
	}
	assertOnlyCurrent(t, entry)
	if _, err := os.Stat(filepath.Join(unpublished, "snapshots")); !os.IsNotExist(err) {
		t.Fatal("unpublished legacy clone retained")
	}
	if _, err := os.Stat(filepath.Join(unpublished, ".stage-aborted")); !os.IsNotExist(err) {
		t.Fatal("abandoned download retained")
	}
}
