package skills

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/yanickxia/agent-env/internal/config"
	"github.com/yanickxia/agent-env/internal/stamp"
)

// pruneTarget describes the scope a prune run owns: which stamp scope to
// enumerate, which skills CLI lock reverses the source→skill mapping, and the
// store directory whose skill subdirectories are candidates for removal.
type pruneTarget struct {
	global      bool
	stampScope  string
	lockPath    string
	skillsDir   string
	claudeLinks string // per-skill claude symlink dir (repo runs only; "" otherwise)
}

// pruneTargetFor derives the prune target from the current context, aligning
// with --force's scope awareness: a repo run owns repo-level (project) installs,
// a --no-repo run owns global (user) installs.
func (r *runner) pruneTargetFor() pruneTarget {
	if r.f.NoRepo {
		return pruneTarget{
			global:     true,
			stampScope: "user",
			lockPath:   LockPath(r.opts.Home, r.opts.ProjectRoot, true),
			skillsDir:  filepath.Join(r.opts.Home, ".agents", "skills"),
		}
	}
	return pruneTarget{
		global:      false,
		stampScope:  "project:" + r.opts.ProjectRoot,
		lockPath:    LockPath(r.opts.Home, r.opts.ProjectRoot, false),
		skillsDir:   filepath.Join(r.opts.ProjectRoot, ".agents", "skills"),
		claudeLinks: filepath.Join(r.opts.ProjectRoot, ".claude", "skills"),
	}
}

// activeEntry is a manifest source the current run considers active, together
// with the skills it declares. wildcard marks `skills = ["*"]`, whose concrete
// names are only knowable through the lock.
type activeEntry struct {
	source   string
	skills   []string
	wildcard bool
}

// pruneActiveEntries returns the manifest entries the current run considers
// active for the target scope. It deliberately ignores the CLI --agent/--skill
// narrowing filters: those only restrict what gets (re)installed, they must
// never make a declared entry look retired and cause its store to be deleted.
// All entries are gated by OS. Global entries are otherwise always active in a
// global run; repo-level entries are gated by profiles/names and repo agents. Inline
// project entries are active without selectors, exactly as in apply.
func (r *runner) pruneActiveEntries(globalScope bool) ([]activeEntry, error) {
	entries, err := config.LoadProjectInstalls(r.opts.ManifestPath, r.repo)
	if err != nil {
		return nil, err
	}
	active := []activeEntry{}
	for _, entry := range entries {
		if entry.Global != globalScope || !config.MatchesOS(entry.OS, runtime.GOOS) {
			continue
		}
		if !entry.Global {
			named := entry.Name != "" && stringInList(r.effectiveNames, entry.Name)
			profiled := len(entry.Profiles) > 0 && profilesIntersect(entry.ProfilesRaw, r.effectiveProf)
			if entry.RepoPath == "" && !named && !profiled {
				continue
			}
			// Repo config agents narrow repo-level entries independently of
			// the CLI --agent filter.
			if r.repo != nil && len(r.repo.Agents) > 0 && !agentsIntersect(entry.AgentsRaw, r.repo.Agents) {
				continue
			}
		}
		source := config.ExpandSource(r.opts.Home, strings.TrimSpace(entry.Source))
		names := splitTrimNonEmpty(entry.SkillsRaw)
		wildcard := false
		for _, n := range names {
			if n == "*" {
				wildcard = true
				break
			}
		}
		active = append(active, activeEntry{source: source, skills: names, wildcard: wildcard})
	}
	sort.Slice(active, func(i, j int) bool { return active[i].source < active[j].source })
	return active, nil
}

// pruneOwners maps each skill name an active entry supplies to that entry's
// source. Declared names are authoritative. A wildcard uses freshly discovered
// source contents when available and otherwise falls back to the lock, which is
// conservative because an unknown extra owner can only prevent a deletion.
func pruneOwners(entries []activeEntry, lock *SkillLock, discovered map[string][]string) map[string][]string {
	owners := map[string][]string{}
	for _, e := range entries {
		names := e.skills
		if e.wildcard {
			if current, ok := discovered[e.source]; ok {
				names = current
			} else {
				names = lock.SkillsFor(e.source)
			}
		}
		for _, n := range names {
			if n == "*" {
				continue
			}
			owners[n] = appendUnique(owners[n], e.source)
		}
	}
	return owners
}

func agentsIntersect(raw string, repoAgents []string) bool {
	agents := splitTrimNonEmpty(raw)
	if len(agents) == 0 {
		// No declared agents: the entry installs for the manifest defaults, so
		// the repo agent narrowing leaves it untouched (mirrors selection.go).
		return true
	}
	for _, a := range agents {
		if stringInList(repoAgents, a) {
			return true
		}
	}
	return false
}

// prune removes store directories and stamps for retired sources. It also
// removes individual skills that disappeared from an active wildcard source,
// but only when every active wildcard can be discovered safely. Installs that
// carry no stamp remain protected as manual `npx skills add` runs. In dry-run
// mode it only reports the plan and changes nothing.
func (r *runner) prune(mode string) error {
	target := r.pruneTargetFor()
	store := stamp.Store{Path: r.opts.StatePath}
	rows := store.List(target.stampScope)
	// Only ownership that existed before this apply began authorizes deletion
	// from an active source. Newly written stamps establish future ownership;
	// they must not retroactively claim historical manual lock entries.
	stampedSources := r.prunePreexistingStamps

	entries, err := r.pruneActiveEntries(target.global)
	if err != nil {
		return err
	}
	activeSet := make(map[string]bool, len(entries))
	for _, e := range entries {
		activeSet[e.source] = true
	}

	lock := ReadLock(target.lockPath)
	discovered := map[string][]string{}
	discoveryComplete := true
	wildcardCount := 0
	for _, entry := range entries {
		if !entry.wildcard {
			continue
		}
		wildcardCount++
		if lock == nil || !stampedSources[entry.source] || len(lock.SkillsFor(entry.source)) == 0 {
			discoveryComplete = false
			continue
		}
		names, err := r.discoverSourceSkillNames(entry.source)
		if err != nil {
			discoveryComplete = false
			fmt.Fprintf(r.errw, "%s: skip active-source discovery for %s: %v\n", config.Prog, entry.source, err)
			continue
		}
		discovered[entry.source] = names
	}
	owners := pruneOwners(entries, lock, discovered)

	dryRun := mode == CmdDryRun
	var stale []stamp.Row
	var removals []lockRemoval
	removedPaths := 0
	removeSkill := func(source, skill, reason string) {
		if skill == "" || filepath.Base(skill) != skill {
			fmt.Fprintf(r.out, "keep (unsafe skill name): %q\n", skill)
			return
		}
		if !discoveryComplete {
			fmt.Fprintf(r.out, "keep (active-source discovery incomplete): %s\n", skill)
			return
		}
		dir := filepath.Join(target.skillsDir, skill)
		printRemoval := func(verb string) {
			if reason == "" {
				fmt.Fprintf(r.out, "%s: %s (source %s) -> %s\n", verb, skill, source, dir)
			} else {
				fmt.Fprintf(r.out, "%s: %s (source %s; %s) -> %s\n", verb, skill, source, reason, dir)
			}
		}
		if dryRun {
			printRemoval("would prune")
			removedPaths++
			removals = append(removals, lockRemoval{source: source, skill: skill})
			return
		}

		// Revalidate immediately before touching the directory. A concurrent
		// installer may have changed this name to a different source.
		if !lockSkillMatches(target.lockPath, source, skill) {
			fmt.Fprintf(r.out, "keep (lock ownership changed): %s\n", skill)
			return
		}
		quarantine := ""
		if _, err := os.Lstat(dir); err == nil {
			quarantine, err = os.MkdirTemp(target.skillsDir, ".agent-env-prune-*")
			if err == nil {
				err = os.Remove(quarantine)
			}
			if err == nil {
				err = os.Rename(dir, quarantine)
			}
			if err != nil {
				fmt.Fprintf(r.errw, "%s: cannot quarantine %s: %v\n", config.Prog, dir, err)
				return
			}
		} else if !os.IsNotExist(err) {
			fmt.Fprintf(r.errw, "%s: cannot inspect %s: %v\n", config.Prog, dir, err)
			return
		}

		// A second check after the atomic move protects a newly reinstalled
		// directory from being removed. If ownership changed, put the old one back.
		if quarantine != "" && !lockSkillMatches(target.lockPath, source, skill) {
			if err := os.Rename(quarantine, dir); err != nil {
				fmt.Fprintf(r.errw, "%s: cannot restore %s after lock change: %v\n", config.Prog, dir, err)
			}
			fmt.Fprintf(r.out, "keep (lock ownership changed): %s\n", skill)
			return
		}
		if quarantine != "" {
			if err := os.RemoveAll(quarantine); err != nil {
				fmt.Fprintf(r.errw, "%s: cannot remove %s: %v\n", config.Prog, quarantine, err)
				if restoreErr := os.Rename(quarantine, dir); restoreErr != nil {
					fmt.Fprintf(r.errw, "%s: cannot restore %s: %v\n", config.Prog, dir, restoreErr)
				}
				return
			}
			r.removeClaudeLink(target.claudeLinks, skill)
		}
		printRemoval("pruned")
		removedPaths++
		removals = append(removals, lockRemoval{source: source, skill: skill})
	}

	// Original source-level prune: the whole declaration is no longer active.
	for _, row := range rows {
		if activeSet[row.Source] {
			continue
		}
		stale = append(stale, row)

		skills := lock.SkillsFor(row.Source)
		if len(skills) == 0 {
			verb := "pruned"
			if dryRun {
				verb = "would prune"
			}
			fmt.Fprintf(r.out, "%s: %s (stamp only; no lock record)\n", verb, row.Source)
			continue
		}
		for _, skill := range skills {
			if len(owners[skill]) > 0 {
				fmt.Fprintf(r.out, "keep (shared with active source): %s\n", skill)
				continue
			}
			removeSkill(row.Source, skill, "")
		}
	}

	// A wildcard declaration stays active when one skill disappears upstream.
	// Handle that case only with complete discovery; otherwise a missing cache
	// or an unparsed source could be mistaken for permission to delete.
	if wildcardCount > 0 && !discoveryComplete {
		fmt.Fprintln(r.out, "active-source prune skipped: skill discovery incomplete")
	}
	if discoveryComplete {
		for _, entry := range entries {
			currentNames, ok := discovered[entry.source]
			if !entry.wildcard || !ok {
				continue
			}
			current := make(map[string]bool, len(currentNames))
			for _, name := range currentNames {
				current[name] = true
			}
			for _, skill := range lock.SkillsFor(entry.source) {
				if current[skill] {
					continue
				}
				if len(owners[skill]) > 0 {
					fmt.Fprintf(r.out, "keep (shared with active source): %s\n", skill)
					continue
				}
				removeSkill(entry.source, skill, "removed from active source")
			}
		}
	}

	if len(stale) == 0 && removedPaths == 0 {
		fmt.Fprintf(r.out, "nothing to prune (%s)\n", target.stampScope)
		return nil
	}
	if dryRun {
		fmt.Fprintf(r.out, "would prune %d path(s), %d stamp(s) [%s]\n", removedPaths, len(stale), target.stampScope)
		return nil
	}

	if err := removeLockSkills(target.lockPath, removals); err != nil {
		return fmt.Errorf("%s: update skills lock after prune: %w", config.Prog, err)
	}
	if err := store.Delete(stale); err != nil {
		return err
	}
	fmt.Fprintf(r.out, "pruned %d path(s), %d stamp(s) [%s]\n", removedPaths, len(stale), target.stampScope)
	return nil
}

// removeClaudeLink deletes <claudeDir>/<skill> only when it is a symlink that
// points at the pruned store directory. Real directories and unrelated links
// are left alone.
func (r *runner) removeClaudeLink(claudeDir, skill string) {
	if claudeDir == "" {
		return
	}
	link := filepath.Join(claudeDir, skill)
	fi, err := os.Lstat(link)
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		return
	}
	dest, err := os.Readlink(link)
	if err != nil {
		return
	}
	if !filepath.IsAbs(dest) {
		dest = filepath.Join(claudeDir, dest)
	}
	if filepath.Base(filepath.Clean(dest)) != skill {
		return
	}
	if err := os.Remove(link); err != nil {
		fmt.Fprintf(r.errw, "%s: cannot remove symlink %s: %v\n", config.Prog, link, err)
	}
}
