package skills

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
)

type lockRemoval struct {
	source string
	skill  string
}

func lockSkillMatches(path, source, skill string) bool {
	for _, name := range ReadLock(path).SkillsFor(source) {
		if name == skill {
			return true
		}
	}
	return false
}

// acquireSkillsMutex serializes every cooperating real agent-env skills apply
// for a lock scope, whether or not it includes --prune. Dry-run never uses it.
func acquireSkillsMutex(path string) (func() error, error) {
	if err := os.MkdirAll(path, 0o755); err != nil {
		return nil, err
	}
	lock := flock.New(filepath.Join(path, ".agent-env-skills.lock"), flock.SetPermissions(0o600))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	locked, err := lock.TryLockContext(ctx, 100*time.Millisecond)
	if err != nil || !locked {
		lock.Close()
		if err == nil {
			err = fmt.Errorf("prune lock is busy")
		}
		return nil, err
	}
	return lock.Close, nil
}

// removeLockSkills removes only records that still belong to the expected
// source. Other fields, including computedHash and dismissed entries, survive.
func removeLockSkills(path string, removals []lockRemoval) error {
	if len(removals) == 0 {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(data, &document); err != nil {
		return err
	}
	var records map[string]json.RawMessage
	if err := json.Unmarshal(document["skills"], &records); err != nil {
		return fmt.Errorf("invalid skills lock records: %w", err)
	}

	for _, removal := range removals {
		raw, found := records[removal.skill]
		if !found {
			continue
		}
		var record struct {
			Source     string `json:"source"`
			SourceURL  string `json:"sourceUrl"`
			SourceType string `json:"sourceType"`
		}
		if err := json.Unmarshal(raw, &record); err != nil {
			return fmt.Errorf("invalid skills lock record for %s: %w", removal.skill, err)
		}
		if record.SourceType == "local" && record.Source != "" && !filepath.IsAbs(record.Source) {
			record.Source = filepath.Join(filepath.Dir(path), record.Source)
		}
		if sourceMatches(removal.source, record.Source) || sourceMatches(removal.source, record.SourceURL) {
			delete(records, removal.skill)
		}
	}

	updatedRecords, err := json.Marshal(records)
	if err != nil {
		return err
	}
	document["skills"] = updatedRecords
	updated, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return err
	}
	updated = append(updated, '\n')

	mode := os.FileMode(0o600)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".skill-lock-prune-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(updated); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// Merge into the latest document above, then refuse to replace it if a
	// concurrent writer changed the file while the update was being prepared.
	current, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(data, current) {
		return fmt.Errorf("skills lock changed during prune; refusing to overwrite concurrent updates")
	}
	return os.Rename(tmpPath, path)
}
