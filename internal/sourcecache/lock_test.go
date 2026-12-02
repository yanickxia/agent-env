package sourcecache

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A separate process is necessary to prove that abnormal termination releases
// the lock without running deferred cleanup.
func TestCacheLockProcessHelper(t *testing.T) {
	if os.Getenv("AGENT_ENV_LOCK_TEST_HELPER") != "1" {
		return
	}
	lock, err := acquireCacheLock(os.Getenv("AGENT_ENV_LOCK_TEST_PATH"), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	fmt.Fprintln(os.Stdout, "locked")
	<-time.After(time.Hour)
}

func TestCacheLockReleasedAfterProcessKilled(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".lockfile")
	cmd := exec.Command(os.Args[0], "-test.run=^TestCacheLockProcessHelper$")
	cmd.Env = append(os.Environ(), "AGENT_ENV_LOCK_TEST_HELPER=1", "AGENT_ENV_LOCK_TEST_PATH="+path)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	ready := make(chan string, 1)
	go func() { line, _ := bufio.NewReader(stdout).ReadString('\n'); ready <- line }()
	select {
	case line := <-ready:
		if strings.TrimSpace(line) != "locked" {
			t.Fatalf("child did not acquire cache lock: %q", line)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("child did not become ready")
	}
	if lock, err := acquireCacheLock(path, 20*time.Millisecond); err == nil {
		lock.Close()
		t.Fatal("another writer stole a live process's cache lock")
	} else if !strings.Contains(err.Error(), "cache busy") {
		t.Fatalf("unexpected contention error: %v", err)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	cmd.Wait()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("test must leave a lock file on disk: %v", err)
	}
	lock, err := acquireCacheLock(path, time.Second)
	if err != nil {
		t.Fatalf("killed process left an unusable lock: %v", err)
	}
	lock.Close()
	// Normal exit also leaves the file reusable rather than unlinking it.
	lock, err = acquireCacheLock(path, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	lock.Close()
}

func TestInterruptedLegacyDirectoryDoesNotBlockDownload(t *testing.T) {
	_, s, cache := makeRepo(t)
	legacy := filepath.Join(cache.entry(s), ".lock")
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	snap, err := cache.Ensure(s, nil, false)
	if err != nil || content(t, snap) != "one" {
		t.Fatalf("legacy lock prevented recovery: %v", err)
	}
	// Recovery does not delete potentially live locks from older binaries.
	if _, err := os.Stat(legacy); err != nil {
		t.Fatal("legacy lock was removed")
	}
}

func TestLookupSharedDoesNotCreateMissingCache(t *testing.T) {
	root := filepath.Join(t.TempDir(), "missing-cache")
	cache := Cache{Root: root}
	s := Source{URL: "https://github.com/example/repo.git"}
	if _, _, err := cache.LookupShared(s); err == nil {
		t.Fatal("missing read lease must fail closed")
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("read lookup created cache content: %v", err)
	}
}

func TestLookupSharedBlocksWriterUntilClose(t *testing.T) {
	_, s, cache := makeRepo(t)
	if _, err := cache.Ensure(s, nil, false); err != nil {
		t.Fatal(err)
	}
	snap, found, err := cache.LookupShared(s)
	if err != nil || !found {
		t.Fatalf("shared lookup: found=%v err=%v", found, err)
	}
	lockPath := filepath.Join(cache.entry(s), ".lockfile")
	if lock, err := acquireCacheLock(lockPath, 20*time.Millisecond); err == nil {
		lock.Close()
		snap.Close()
		t.Fatal("writer acquired the cache while a read lease was held")
	}
	if err := snap.Close(); err != nil {
		t.Fatal(err)
	}
	lock, err := acquireCacheLock(lockPath, time.Second)
	if err != nil {
		t.Fatalf("writer did not acquire released cache: %v", err)
	}
	lock.Close()
}
