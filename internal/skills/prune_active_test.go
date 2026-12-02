package skills

import (
	"path/filepath"
	"strings"
	"testing"
)

func writeActiveWildcardManifest(f *fixture, sources ...string) {
	f.t.Helper()
	f.writeRepo(`profiles = ["base"]`)
	var manifest strings.Builder
	for _, source := range sources {
		manifest.WriteString("\n[[installs]]\nsource = \"" + source + "\"\nagents = [\"codex\"]\nskills = [\"*\"]\nprofiles = [\"base\"]\n")
	}
	f.writeManifest(manifest.String())
}

func TestPruneApplyRequiresPreexistingOwnershipBeforeActiveDeletion(t *testing.T) {
	f := newFixture(t)
	source := filepath.Join(f.dir, "practices")
	writeTestSkill(t, source, "current/SKILL.md", "current")
	storeDir := filepath.Join(f.dir, ".agents", "skills")
	mkdirs(t, storeDir, "current", "old")
	lockPath := filepath.Join(f.dir, "skills-lock.json")
	writeLockFile(t, lockPath, map[string][]string{source: {"current", "old"}})
	// The same state can come from a manual install. The first apply may claim
	// future ownership but must not retroactively delete the historical copy.
	f.write(f.state, "")
	writeActiveWildcardManifest(f, source)

	opts := f.opts
	opts.Prune = true
	out, errb, err := f.runWith(opts, Filters{Command: CmdApply, NonInteractive: true})
	if err != nil {
		t.Fatalf("first apply failed: %v\nstdout=%s\nstderr=%s", err, out, errb)
	}
	mustExist(t, filepath.Join(storeDir, "old"))
	if !strings.Contains(out, "active-source prune skipped") || strings.Contains(out, "pruned: old") {
		t.Fatalf("first apply retroactively claimed a manual install:\n%s", out)
	}
	state := readFileOrEmpty(t, f.state)
	fields := strings.Fields(state)
	if len(fields) != 3 || fields[0] != source || fields[1] != "project:"+f.dir || fields[2] == "" {
		t.Fatalf("complete prune apply must write a non-empty project signature:\n%s", state)
	}
	if lock := ReadLock(lockPath); lock == nil {
		t.Fatal("lock missing after first apply")
	} else if _, found := lock.Skills["old"]; !found {
		t.Fatal("first apply must leave the historical lock record alone")
	}

	// With ownership established before the second run begins, the same deleted
	// source skill is now safe to prune and remove from the lock.
	out, errb, err = f.runWith(opts, Filters{Command: CmdApply, NonInteractive: true})
	if err != nil {
		t.Fatalf("second apply failed: %v\nstdout=%s\nstderr=%s", err, out, errb)
	}
	mustNotExist(t, filepath.Join(storeDir, "old"))
	mustExist(t, filepath.Join(storeDir, "current"))
	if !strings.Contains(out, "pruned: old (source "+source+"; removed from active source)") ||
		!strings.Contains(out, "pruned 1 path(s), 0 stamp(s)") {
		t.Fatalf("missing active-source prune result:\n%s", out)
	}
	lock := ReadLock(lockPath)
	if lock == nil {
		t.Fatal("lock missing after prune")
	}
	if _, found := lock.Skills["old"]; found {
		t.Fatal("stale lock record must be removed")
	}
	if _, found := lock.Skills["current"]; !found {
		t.Fatal("current lock record must survive")
	}
}

func TestPruneDryRunListsDeletedActiveWildcardWithoutChanges(t *testing.T) {
	f := newFixture(t)
	source := filepath.Join(f.dir, "practices")
	writeTestSkill(t, source, "current/SKILL.md", "current")
	storeDir := filepath.Join(f.dir, ".agents", "skills")
	mkdirs(t, storeDir, "current", "old")
	lockPath := filepath.Join(f.dir, "skills-lock.json")
	writeLockFile(t, lockPath, map[string][]string{source: {"current", "old"}})
	stateBefore := source + "\tproject:" + f.dir + "\tSIG\n"
	f.write(f.state, stateBefore)
	writeActiveWildcardManifest(f, source)

	opts := f.opts
	opts.Prune = true
	out, _, err := f.runWith(opts, Filters{Command: CmdDryRun, NonInteractive: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "would prune: old (source "+source+"; removed from active source)") {
		t.Fatalf("missing dry-run plan:\n%s", out)
	}
	mustExist(t, filepath.Join(storeDir, "old"))
	if got := readFileOrEmpty(t, f.state); got != stateBefore {
		t.Fatalf("dry-run changed stamps:\nbefore=%q\nafter=%q", stateBefore, got)
	}
	if lock := ReadLock(lockPath); lock == nil {
		t.Fatal("lock missing after dry-run")
	} else if _, found := lock.Skills["old"]; !found {
		t.Fatal("dry-run changed lock")
	}
}

func TestPruneDryRunActiveWildcardWithoutStampProtectsManualInstall(t *testing.T) {
	f := newFixture(t)
	source := filepath.Join(f.dir, "practices")
	writeTestSkill(t, source, "current/SKILL.md", "current")
	storeDir := filepath.Join(f.dir, ".agents", "skills")
	mkdirs(t, storeDir, "current", "old")
	writeLockFile(t, filepath.Join(f.dir, "skills-lock.json"), map[string][]string{source: {"current", "old"}})
	f.write(f.state, "")
	writeActiveWildcardManifest(f, source)

	opts := f.opts
	opts.Prune = true
	out, _, err := f.runWith(opts, Filters{Command: CmdDryRun, NonInteractive: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "would prune: old") || !strings.Contains(out, "active-source prune skipped") {
		t.Fatalf("unstamped install must not be pruned:\n%s", out)
	}
	mustExist(t, filepath.Join(storeDir, "old"))
}

func TestPruneActiveWildcardSkipsIncompleteDiscovery(t *testing.T) {
	f := newFixture(t)
	source := filepath.Join(f.dir, "practices")
	writeTestSkill(t, source, "current/SKILL.md", "[not-a-string]")
	storeDir := filepath.Join(f.dir, ".agents", "skills")
	mkdirs(t, storeDir, "current", "old")
	writeLockFile(t, filepath.Join(f.dir, "skills-lock.json"), map[string][]string{source: {"current", "old"}})
	f.write(f.state, source+"\tproject:"+f.dir+"\tSIG\n")
	writeActiveWildcardManifest(f, source)

	opts := f.opts
	opts.Prune = true
	out, errb, err := f.runWith(opts, Filters{Command: CmdDryRun, NonInteractive: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "active-source prune skipped") || !strings.Contains(errb, "skip active-source discovery") {
		t.Fatalf("missing discovery skip notice:\nstdout=%s\nstderr=%s", out, errb)
	}
	mustExist(t, filepath.Join(storeDir, "old"))
}

func TestPruneRetiredSourceKeepsSharedNameWhenActiveDiscoveryFails(t *testing.T) {
	f := newFixture(t)
	activeSource := filepath.Join(f.dir, "active")
	retiredSource := "example/retired"
	// The active source cannot be parsed, so prune cannot prove whether it
	// still supplies the same name as the retired source.
	writeTestSkill(t, activeSource, "current/SKILL.md", "[not-a-string]")
	storeDir := filepath.Join(f.dir, ".agents", "skills")
	mkdirs(t, storeDir, "shared")
	writeLockFile(t, filepath.Join(f.dir, "skills-lock.json"), map[string][]string{
		retiredSource: {"shared"},
	})
	f.write(f.state, activeSource+"\tproject:"+f.dir+"\tSIGA\n"+retiredSource+"\tproject:"+f.dir+"\tSIGR\n")
	writeActiveWildcardManifest(f, activeSource)

	opts := f.opts
	opts.Prune = true
	out, _, err := f.runWith(opts, Filters{Command: CmdDryRun, NonInteractive: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "keep (active-source discovery incomplete): shared") || strings.Contains(out, "would prune: shared") {
		t.Fatalf("incomplete active discovery must block retired-source deletion too:\n%s", out)
	}
	mustExist(t, filepath.Join(storeDir, "shared"))
}

func TestPruneActiveWildcardKeepsSkillSharedWithAnotherWildcard(t *testing.T) {
	f := newFixture(t)
	sourceA := filepath.Join(f.dir, "source-a")
	sourceB := filepath.Join(f.dir, "source-b")
	writeTestSkill(t, sourceA, "a-current/SKILL.md", "a-current")
	writeTestSkill(t, sourceB, "shared/SKILL.md", "shared")
	writeTestSkill(t, sourceB, "other/SKILL.md", "other")
	storeDir := filepath.Join(f.dir, ".agents", "skills")
	mkdirs(t, storeDir, "a-current", "shared", "other")
	// The lock can point a shared name at only one source. Discovery of source-b
	// must still protect it when source-a no longer contains that skill.
	writeLockFile(t, filepath.Join(f.dir, "skills-lock.json"), map[string][]string{
		sourceA: {"a-current", "shared"},
		sourceB: {"other"},
	})
	f.write(f.state, sourceA+"\tproject:"+f.dir+"\tSIGA\n"+sourceB+"\tproject:"+f.dir+"\tSIGB\n")
	writeActiveWildcardManifest(f, sourceA, sourceB)

	opts := f.opts
	opts.Prune = true
	out, _, err := f.runWith(opts, Filters{Command: CmdDryRun, NonInteractive: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "keep (shared with active source): shared") || strings.Contains(out, "would prune: shared") {
		t.Fatalf("shared skill protection failed:\n%s", out)
	}
	mustExist(t, filepath.Join(storeDir, "shared"))
}
