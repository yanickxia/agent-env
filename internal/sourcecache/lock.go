package sourcecache

import (
	"context"
	"errors"
	"fmt"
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
