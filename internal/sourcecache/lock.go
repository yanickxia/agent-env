package sourcecache

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
)

const cacheLockTimeout = 30 * time.Second

// The file may remain on disk, but only a live process can hold its OS lock.
// Never remove it: doing so would let two writers lock different file handles.
// Use a different name from the legacy .lock directories so interrupted old
// installations cannot block recovery with the new binary.
func acquireCacheLock(path string, timeout time.Duration) (*flock.Flock, error) {
	lock := flock.New(path, flock.SetPermissions(0o600))
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	locked, err := lock.TryLockContext(ctx, 100*time.Millisecond)
	if err != nil || !locked {
		lock.Close()
		if errors.Is(err, context.DeadlineExceeded) || !locked && err == nil {
			return nil, fmt.Errorf("cache busy: another agent-env process is using this source (%s); retry after it finishes", path)
		}
		return nil, fmt.Errorf("cannot lock cache %s: %w", path, err)
	}
	return lock, nil
}

// LookupShared returns an existing snapshot under a shared read lease. Unlike
// Acquire, it never downloads, creates cache directories, or creates a lock
// file. The lease blocks cache replacement and cleanup until Snapshot.Close.
func (c Cache) LookupShared(s Source) (Snapshot, bool, error) {
	lockPath := filepath.Join(c.entry(s), ".lockfile")
	if _, err := os.Stat(lockPath); err != nil {
		if os.IsNotExist(err) {
			return Snapshot{}, false, fmt.Errorf("cache read lease unavailable: %w", err)
		}
		return Snapshot{}, false, err
	}
	lock := flock.New(lockPath)
	ctx, cancel := context.WithTimeout(context.Background(), cacheLockTimeout)
	defer cancel()
	locked, err := lock.TryRLockContext(ctx, 100*time.Millisecond)
	if err != nil || !locked {
		lock.Close()
		if errors.Is(err, context.DeadlineExceeded) || !locked && err == nil {
			return Snapshot{}, false, fmt.Errorf("cache busy: another agent-env process is updating this source (%s); retry after it finishes", lockPath)
		}
		return Snapshot{}, false, fmt.Errorf("cannot read-lock cache %s: %w", lockPath, err)
	}

	snap, found, err := c.Lookup(s)
	if err != nil || !found {
		lock.Close()
		return Snapshot{}, found, err
	}
	snap.lease = lock
	return snap, true, nil
}
