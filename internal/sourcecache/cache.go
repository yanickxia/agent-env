package sourcecache

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/gofrs/flock"
)

const originFile = ".agent-env-source.json"
const skillsFormat = 2

type Cache struct {
	Root   string
	Stdout io.Writer
	Stderr io.Writer
}

type Snapshot struct {
	Source           Source `json:"source"`
	Revision         string `json:"revision"`
	UpstreamRevision string `json:"upstream_revision,omitempty"`
	Format           int    `json:"format,omitempty"`
	Path             string `json:"-"`
	Legacy           bool   `json:"-"`
	Refreshed        bool   `json:"-"`
	lease            *flock.Flock
}

// Close releases a source acquired for installation. Updates must wait until
// the installer has finished reading the current skill files.
func (s *Snapshot) Close() error {
	if s.lease == nil {
		return nil
	}
	err := s.lease.Close()
	s.lease = nil
	return err
}

func (c Cache) entry(s Source) string { return filepath.Join(c.Root, "sources", s.key()) }

// Lookup is strictly local. Only skills/ is exposed; its target carries both
// files and metadata, so swapping that link publishes one consistent version.
func (c Cache) Lookup(s Source) (Snapshot, bool, error) {
	entry := c.entry(s)
	target, err := os.Readlink(filepath.Join(entry, "skills"))
	if err == nil {
		if filepath.Base(target) != target || !strings.HasPrefix(target, ".data-") {
			return Snapshot{}, false, fmt.Errorf("invalid cache target: %s", target)
		}
		data, err := os.ReadFile(filepath.Join(entry, target, originFile))
		if os.IsNotExist(err) {
			return Snapshot{}, false, nil
		}
		if err != nil {
			return Snapshot{}, false, err
		}
		var snap Snapshot
		if err := json.Unmarshal(data, &snap); err != nil {
			return Snapshot{}, false, err
		}
		if snap.Format != skillsFormat || snap.Source.key() != s.key() || snap.Revision == "" {
			return Snapshot{}, false, fmt.Errorf("invalid skills cache metadata")
		}
		snap.Path = filepath.Join(entry, "skills")
		return snap, true, nil
	}
	if !os.IsNotExist(err) {
		return Snapshot{}, false, err
	}
	return c.lookupLegacy(s)
}

func (c Cache) lookupLegacy(s Source) (Snapshot, bool, error) {
	entry := filepath.Join(c.Root, "sources", s.legacyKey())
	data, err := os.ReadFile(filepath.Join(entry, "current.json"))
	if os.IsNotExist(err) {
		return Snapshot{}, false, nil
	}
	if err != nil {
		return Snapshot{}, false, err
	}
	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return Snapshot{}, false, err
	}
	if snap.Revision == "" || filepath.Base(snap.Revision) != snap.Revision || snap.Source.legacyKey() != s.legacyKey() {
		return Snapshot{}, false, fmt.Errorf("invalid legacy cache metadata")
	}
	snap.Path = filepath.Join(entry, "snapshots", snap.Revision, "content", s.Subdir)
	st, err := os.Stat(snap.Path)
	if os.IsNotExist(err) {
		return Snapshot{}, false, nil
	}
	if err != nil {
		return Snapshot{}, false, err
	}
	if !st.IsDir() {
		return Snapshot{}, false, fmt.Errorf("legacy source is not a directory")
	}
	// Force one local conversion even if an old full-repository stamp matches.
	snap.Revision += "-legacy"
	snap.Legacy = true
	return snap, true, nil
}

// Ensure populates or explicitly refreshes a cache without keeping a lease.
// Installers use Acquire and hold the lease until all agents finish copying.
func (c Cache) Ensure(s Source, env []string, update bool) (Snapshot, error) {
	snap, err := c.Acquire(s, env, update)
	if err != nil {
		return Snapshot{}, err
	}
	if err := snap.Close(); err != nil {
		return Snapshot{}, err
	}
	return snap, nil
}

func (c Cache) Acquire(s Source, env []string, update bool) (Snapshot, error) {
	entry := c.entry(s)
	if err := os.MkdirAll(entry, 0o700); err != nil {
		return Snapshot{}, err
	}
	lock, err := acquireCacheLock(filepath.Join(entry, ".lockfile"), cacheLockTimeout)
	if err != nil {
		return Snapshot{}, err
	}
	success := false
	defer func() {
		if !success {
			lock.Close()
		}
	}()
	if err := c.cleanupEntry(s); err != nil {
		return Snapshot{}, err
	}
	snap, found, err := c.Lookup(s)
	if err != nil && !update {
		return Snapshot{}, err
	}
	if err != nil {
		snap, found = Snapshot{}, false
	}
	if found && snap.Legacy && s.key() != s.legacyKey() {
		legacyDir := filepath.Join(c.Root, "sources", s.legacyKey())
		legacyLock, err := acquireCacheLock(filepath.Join(legacyDir, ".lockfile"), cacheLockTimeout)
		if err != nil {
			return Snapshot{}, err
		}
		defer legacyLock.Close()
		snap, found, err = c.Lookup(s)
		if err != nil {
			return Snapshot{}, err
		}
	}
	if found && !snap.Legacy && !update {
		snap.lease = lock
		success = true
		return snap, nil
	}
	upstream := ""
	if !found || !snap.Legacy || update {
		// A failed/unsupported probe falls back to the original full update.
		upstream, _ = upstreamRevision(s, env)
		if found && !snap.Legacy && update && upstream != "" && snap.UpstreamRevision == upstream {
			snap.lease = lock
			success = true
			return snap, nil
		}
	}
	stage, err := os.MkdirTemp(entry, ".stage-")
	if err != nil {
		return Snapshot{}, err
	}
	defer os.RemoveAll(stage)
	input := ""
	if found && snap.Legacy && !update {
		input = snap.Path
	}
	store, err := c.installSource(s, input, stage, env)
	if err != nil {
		return Snapshot{}, err
	}
	if err := stripGitMetadata(store); err != nil {
		return Snapshot{}, err
	}
	if n, err := countSkills(store); err != nil || n == 0 {
		return Snapshot{}, fmt.Errorf("source produced no cached skills: %s", s.String())
	}
	revision := strings.TrimPrefix(filepath.Base(stage), ".stage-")
	active := ".data-" + revision
	dataDir := filepath.Join(entry, active)
	if err := os.Rename(store, dataDir); err != nil {
		return Snapshot{}, err
	}
	published := false
	defer func() {
		if !published {
			os.RemoveAll(dataDir)
		}
	}()
	snap = Snapshot{Source: s, Revision: revision, UpstreamRevision: upstream, Format: skillsFormat, Path: filepath.Join(entry, "skills"), Refreshed: true}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return Snapshot{}, err
	}
	if err := os.WriteFile(filepath.Join(dataDir, originFile), data, 0o600); err != nil {
		return Snapshot{}, err
	}
	next := filepath.Join(entry, ".next-"+revision)
	defer os.Remove(next)
	if err := os.Symlink(active, next); err != nil {
		return Snapshot{}, err
	}
	if err := os.Rename(next, snap.Path); err != nil {
		return Snapshot{}, err
	}
	published = true
	// The source lock prevents readers from using an old copy during cleanup.
	if err := c.cleanupEntry(s); err != nil {
		return Snapshot{}, err
	}
	snap.lease = lock
	success = true
	return snap, nil
}

func (c Cache) installSource(s Source, local, stage string, env []string) (string, error) {
	work := filepath.Join(stage, "install")
	tmp := filepath.Join(stage, "tmp")
	for _, dir := range []string{work, tmp} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
	}
	input := local
	if input == "" && s.Download && artifactURL(s.URL) {
		input = filepath.Join(stage, "download")
		if err := downloadArtifact(s.URL, input); err != nil {
			return "", err
		}
	}
	if input == "" {
		var supported bool
		input, supported = s.installerInput()
		if !supported {
			var err error
			input, err = c.cloneTemporary(s, stage, env)
			if err != nil {
				return "", err
			}
		}
	}
	args := []string{"--yes", "skills", "add", input, "--copy", "-a", "codex", "--skill", "*", "--full-depth", "-y"}
	cmd := exec.Command("npx", args...)
	cmd.Dir = work
	cmd.Env = append(commandEnv(env), "TMPDIR="+tmp, "TMP="+tmp, "TEMP="+tmp)
	cmd.Stdout, cmd.Stderr = c.Stdout, c.Stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("cache skills from %s: %w", s.String(), err)
	}
	return filepath.Join(work, ".agents", "skills"), nil
}

// Git is only a temporary fallback for selections not expressible as an
// installer input. It never becomes the permanent cache content.
func (c Cache) cloneTemporary(s Source, stage string, env []string) (string, error) {
	dir := filepath.Join(stage, "clone")
	args := []string{"clone", "--depth", "1"}
	if s.Ref != "" {
		args = append(args, "--branch", s.Ref)
	}
	args = append(args, "--", s.URL, dir)
	cmd := exec.Command("git", args...)
	cmd.Env = commandEnv(env)
	cmd.Stdout, cmd.Stderr = c.Stdout, c.Stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("temporary download %s: %w", s.String(), err)
	}
	return filepath.Join(dir, s.Subdir), nil
}

func commandEnv(extra []string) []string {
	return append(append(os.Environ(), extra...), "DISABLE_TELEMETRY=1", "GIT_TERMINAL_PROMPT=0", "npm_config_prefer_offline=true")
}

func stripGitMetadata(root string) error {
	return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() == ".git" {
			if err := os.RemoveAll(path); err != nil {
				return err
			}
			if d.IsDir() {
				return filepath.SkipDir
			}
		}
		return nil
	})
}

func countSkills(root string) (int, error) {
	n := 0
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && d.Name() == "SKILL.md" {
			n++
		}
		return nil
	})
	return n, err
}

func (c Cache) cleanupEntry(s Source) error {
	return cleanupDirectory(c.entry(s))
}

func cleanupDirectory(entry string) error {
	active, err := os.Readlink(filepath.Join(entry, "skills"))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if active != "" && (filepath.Base(active) != active || !strings.HasPrefix(active, ".data-")) {
		return fmt.Errorf("invalid cache target: %s", active)
	}
	_, legacyErr := os.Stat(filepath.Join(entry, "current.json"))
	entries, err := os.ReadDir(entry)
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		remove := strings.HasPrefix(name, ".stage-") || strings.HasPrefix(name, ".next-") || strings.HasPrefix(name, ".data-") && name != active
		if (active != "" || os.IsNotExist(legacyErr)) && (name == "snapshots" || name == "current.json") {
			remove = true
		}
		if remove {
			if err := os.RemoveAll(filepath.Join(entry, name)); err != nil {
				return err
			}
		}
	}
	return nil
}

// Clean converts existing full-repository caches locally and removes abandoned
// work directories. It does not check upstream or download new skill versions.
func (c Cache) Clean() error {
	sources, err := c.Sources()
	if err != nil {
		return err
	}
	for _, s := range sources {
		if _, found, err := c.Lookup(s); err != nil {
			return err
		} else if !found {
			continue
		}
		if _, err := c.Ensure(s, nil, false); err != nil {
			return err
		}
	}
	entries, err := os.ReadDir(filepath.Join(c.Root, "sources"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(c.Root, "sources", e.Name())
		lock, err := acquireCacheLock(filepath.Join(dir, ".lockfile"), cacheLockTimeout)
		if err != nil {
			return err
		}
		if err := cleanupDirectory(dir); err != nil {
			lock.Close()
			return err
		}
		lock.Close()
	}
	return nil
}

func (c Cache) Sources() ([]Source, error) {
	entries, err := os.ReadDir(filepath.Join(c.Root, "sources"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var result []Source
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(c.Root, "sources", e.Name())
		data, err := os.ReadFile(filepath.Join(dir, "skills", originFile))
		if os.IsNotExist(err) {
			data, err = os.ReadFile(filepath.Join(dir, "current.json"))
		}
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var snap Snapshot
		if err := json.Unmarshal(data, &snap); err != nil {
			return nil, err
		}
		if snap.Source.key() != e.Name() {
			return nil, fmt.Errorf("invalid cache source: %s", e.Name())
		}
		result = append(result, snap.Source)
	}
	return result, nil
}

// Keep old installer-lock associations even after legacy content is removed.
func MatchesPath(declared, local string) bool {
	if !filepath.IsAbs(local) {
		return false
	}
	s, err := Parse(declared, "")
	if err != nil || s.Local {
		return false
	}
	parts := strings.Split(filepath.Clean(local), string(filepath.Separator))
	for i, part := range parts {
		if part != "sources" || i+1 >= len(parts) {
			continue
		}
		if parts[i+1] == s.key() && len(parts) == i+3 && parts[i+2] == "skills" {
			return true
		}
		if parts[i+1] == s.legacyKey() && len(parts) >= i+5 && parts[i+2] == "snapshots" && strings.HasPrefix(parts[i+3], "rev-") && parts[i+4] == "content" {
			return filepath.Clean(filepath.Join(parts[i+5:]...)) == filepath.Clean(s.Subdir)
		}
	}
	return false
}

func (s Source) String() string {
	if s.Subdir != "" && s.Raw != "" {
		return s.Raw
	}
	if s.Ref != "" {
		return s.URL + "#" + s.Ref
	}
	return s.URL
}

func RevisionSource(source, revision string) string {
	if revision == "" {
		return source
	}
	return strings.Join([]string{source, "cache", revision}, "|")
}
