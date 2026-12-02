package sourcecache

import (
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Cache Test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=Cache Test", "GIT_COMMITTER_EMAIL=test@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func makeRepo(t *testing.T) (string, Source, Cache) {
	t.Helper()
	enableInstaller(t)
	root := t.TempDir()
	repo := filepath.Join(root, "upstream")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init", "-b", "main")
	commit(t, repo, "one")
	s, err := Parse((&url.URL{Scheme: "file", Path: filepath.ToSlash(repo)}).String(), root)
	if err != nil {
		t.Fatal(err)
	}
	return repo, s, Cache{Root: filepath.Join(root, "cache"), Stdout: io.Discard, Stderr: io.Discard}
}

func commit(t *testing.T, repo, value string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repo, "SKILL.md"), []byte(value), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-m", value)
}

func content(t *testing.T, snap Snapshot) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(snap.Path, "test-skill", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestCacheOfflineReuseExplicitUpdateAndFailure(t *testing.T) {
	repo, s, cache := makeRepo(t)
	first, err := cache.Ensure(s, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	commit(t, repo, "two")
	// Even with upstream changed, apply-style Ensure does not refresh.
	hit, err := cache.Ensure(s, nil, false)
	if err != nil || hit.Revision != first.Revision || content(t, hit) != "one" {
		t.Fatalf("unexpected refresh: %v %+v", err, hit)
	}
	// An unavailable upstream and unavailable git must not affect a hit.
	if err := os.Rename(repo, repo+"-offline"); err != nil {
		t.Fatal(err)
	}
	previousPath := os.Getenv("PATH")
	t.Setenv("PATH", "")
	hit, err = cache.Ensure(s, nil, false)
	if err != nil || content(t, hit) != "one" {
		t.Fatalf("offline hit failed: %v", err)
	}
	t.Setenv("PATH", previousPath)
	if err := os.Rename(repo+"-offline", repo); err != nil {
		t.Fatal(err)
	}
	updated, err := cache.Ensure(s, nil, true)
	if err != nil || updated.Revision == first.Revision || content(t, updated) != "two" {
		t.Fatalf("explicit update failed: %v", err)
	}
	if first.Path != updated.Path {
		t.Fatal("updates must expose one stable skills directory")
	}
	if !MatchesPath(s.String(), first.Path) || !MatchesPath(s.String(), updated.Path) {
		t.Fatal("older/newer lock sources lost their origin")
	}
	if err := os.Rename(repo, repo+"-offline"); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Ensure(s, nil, true); err == nil {
		t.Fatal("update must report unavailable upstream")
	}
	hit, ok, err := cache.Lookup(s)
	if err != nil || !ok || hit.Revision != updated.Revision {
		t.Fatalf("failed update discarded cache: %v %+v", err, hit)
	}
	assertOnlyCurrent(t, cache.entry(s))
}

func TestCacheUpdateSkipsUnchangedUpstream(t *testing.T) {
	repo, s, cache := makeRepo(t)
	first, err := cache.Ensure(s, nil, false)
	if err != nil || !first.Refreshed {
		t.Fatalf("initial cache fill: %+v %v", first, err)
	}
	unchanged, err := cache.Ensure(s, nil, true)
	if err != nil || unchanged.Refreshed || unchanged.Revision != first.Revision || content(t, unchanged) != "one" {
		t.Fatalf("unchanged upstream was downloaded again: %+v %v", unchanged, err)
	}
	commit(t, repo, "two")
	updated, err := cache.Ensure(s, nil, true)
	if err != nil || !updated.Refreshed || updated.Revision == first.Revision || content(t, updated) != "two" {
		t.Fatalf("changed upstream was not refreshed: %+v %v", updated, err)
	}
	unchanged, err = cache.Ensure(s, nil, true)
	if err != nil || unchanged.Refreshed || unchanged.Revision != updated.Revision || content(t, unchanged) != "two" {
		t.Fatalf("new upstream revision was not reused: %+v %v", unchanged, err)
	}
}

func TestConcurrentMissPublishesOneSnapshot(t *testing.T) {
	_, s, cache := makeRepo(t)
	var wg sync.WaitGroup
	results := make(chan Snapshot, 6)
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			snap, err := cache.Ensure(s, nil, false)
			if err != nil {
				t.Error(err)
				return
			}
			results <- snap
		}()
	}
	wg.Wait()
	close(results)
	revision := ""
	for snap := range results {
		if revision != "" && revision != snap.Revision {
			t.Fatal("concurrent misses downloaded duplicate snapshots")
		}
		revision = snap.Revision
	}
}

func TestRefAndSubdirectoryIsolation(t *testing.T) {
	repo, s, cache := makeRepo(t)
	if err := os.Mkdir(filepath.Join(repo, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "nested", "SKILL.md"), []byte("nested"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-m", "nested")
	git(t, repo, "tag", "v1")
	s.Ref = "v1"
	first, err := cache.Ensure(s, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	s.Subdir = "nested"
	nested, err := cache.Ensure(s, nil, false)
	if err != nil || nested.Revision == first.Revision || content(t, nested) != "nested" {
		t.Fatalf("subdirectory selection was not isolated: %v", err)
	}
	s.Subdir = "missing"
	if _, err := cache.Ensure(s, nil, false); err == nil {
		t.Fatal("missing subdir must fail without refreshing")
	}
	if _, ok, _ := cache.Lookup(s); ok {
		t.Fatal("missing subdirectory produced a cache")
	}
	other := s
	other.Ref, other.Subdir = "main", ""
	if _, ok, err := cache.Lookup(other); err != nil || ok {
		t.Fatal("different refs shared a cache")
	}
}

func assertOnlyCurrent(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	dataCopies := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".data-") {
			dataCopies++
		}
		if e.Name() == "snapshots" || strings.HasPrefix(e.Name(), ".stage-") || strings.HasPrefix(e.Name(), ".next-") {
			t.Fatalf("old/temporary cache retained: %s", e.Name())
		}
	}
	if dataCopies != 1 {
		t.Fatalf("current cache copies = %d, want 1", dataCopies)
	}
	filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			t.Error(err)
			return err
		}
		if d.Name() == ".git" {
			t.Errorf("cached git metadata: %s", path)
		}
		return nil
	})
}

func TestParseSources(t *testing.T) {
	for _, tc := range []struct {
		input, upstream, ref, subdir string
		local, download              bool
	}{
		{"owner/repo", "https://github.com/owner/repo.git", "", "", false, false},
		{"github:owner/repo/skills#feature/a", "https://github.com/owner/repo.git", "feature/a", "skills", false, false},
		{"https://github.com/owner/repo/tree/main/skills", "https://github.com/owner/repo.git", "main", "skills", false, false},
		{"https://gitlab.example.com/group/nested/repo/-/tree/v1/skills", "https://gitlab.example.com/group/nested/repo.git", "v1", "skills", false, false},
		{"git@code.byted.org:team/repo.git#main", "git@code.byted.org:team/repo.git", "main", "", false, false},
		{"ssh://git@example.com/team/repo.git", "ssh://git@example.com/team/repo.git", "", "", false, false},
		{"https://example.com/skills.zip", "https://example.com/skills.zip", "", "", false, true},
		{"https://raw.githubusercontent.com/owner/repo/main/SKILL.md", "https://raw.githubusercontent.com/owner/repo/main/SKILL.md", "", "", false, true},
		{"https://example.com/.well-known/skills", "https://example.com/.well-known/skills", "", "", false, true},
		{"./skills", "./skills", "", "", true, false},
		{"../skills", "../skills", "", "", true, false},
	} {
		t.Run(tc.input, func(t *testing.T) {
			s, err := Parse(tc.input, t.TempDir())
			if err != nil || s.URL != tc.upstream || s.Ref != tc.ref || s.Subdir != tc.subdir || s.Local != tc.local || s.Download != tc.download {
				t.Fatalf("parse: %+v %v", s, err)
			}
		})
	}
	for _, bad := range []string{"owner/repo/../../outside", "owner/repo/..", "owner/repo/skills\\..\\outside"} {
		if _, err := Parse(bad, ""); err == nil {
			t.Fatalf("unsafe subdirectory accepted: %s", bad)
		}
	}
}
