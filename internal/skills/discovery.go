package skills

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/yanickxia/agent-env/internal/sourcecache"
	"gopkg.in/yaml.v3"
)

// skillSearchDirs mirrors the priority locations used by vercel-labs/skills.
// The recursive pass below intentionally supplements them: including an extra
// valid skill can only make prune more conservative, never delete more.
var skillSearchDirs = []string{
	".", "skills", "skills/.curated", "skills/.experimental", "skills/.system",
	".agents/skills", ".claude/skills", ".cline/skills", ".codebuddy/skills",
	".codex/skills", ".commandcode/skills", ".continue/skills", ".github/skills",
	".goose/skills", ".iflow/skills", ".junie/skills", ".kilocode/skills",
	".kiro/skills", ".mux/skills", ".neovate/skills", ".opencode/skills",
	".openhands/skills", ".pi/skills", ".qoder/skills", ".roo/skills",
	".trae/skills", ".windsurf/skills", ".zencoder/skills",
}

var skillSkipDirs = map[string]bool{
	"node_modules": true,
	".git":         true,
	"dist":         true,
	"build":        true,
	"__pycache__":  true,
}

// discoverSourceSkillNames resolves a declared source without downloading it.
// Remote sources are inspected only when an existing shared cache is available.
func (r *runner) discoverSourceSkillNames(source string) ([]string, error) {
	parsed, err := sourcecache.Parse(source, r.opts.ProjectRoot)
	if err != nil {
		return nil, err
	}
	path := source
	if !parsed.Local {
		snap, found, err := (sourcecache.Cache{Root: r.opts.CacheDir}).LookupShared(parsed)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, fmt.Errorf("no local cache")
		}
		defer snap.Close()
		path = snap.Path
	} else if !filepath.IsAbs(path) {
		path = filepath.Join(r.opts.ProjectRoot, path)
	}
	return discoverSkillNames(path)
}

// discoverSkillNames returns the valid frontmatter names found under root.
// Any readable SKILL.md with an unsupported name scalar fails the whole scan:
// prune must not mistake a valid but unparsed skill for a deleted one.
func discoverSkillNames(root string) ([]string, error) {
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	root = resolved
	if st, err := os.Stat(root); err != nil {
		return nil, err
	} else if !st.IsDir() {
		return nil, fmt.Errorf("skill source is not a directory: %s", root)
	}
	// Plugin manifests can declare explicit skill directories outside the
	// normal depth-limited search. Disable automatic deletion rather than
	// treating a deep but valid plugin skill as missing.
	for _, dir := range []string{".claude-plugin", ".cursor-plugin"} {
		if st, err := os.Stat(filepath.Join(root, dir)); err == nil && st.IsDir() {
			return nil, fmt.Errorf("plugin manifest directory %s requires explicit discovery", dir)
		} else if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
	}
	if _, err := os.Stat(filepath.Join(root, "skills.sh.json")); err == nil {
		return nil, fmt.Errorf("skills.sh.json requires explicit discovery")
	} else if !os.IsNotExist(err) {
		return nil, err
	}

	paths := map[string]bool{}
	addSkillFile := func(path string) {
		if st, err := os.Stat(path); err == nil && st.Mode().IsRegular() {
			paths[path] = true
		}
	}
	addSkillFile(filepath.Join(root, "SKILL.md"))
	for _, rel := range skillSearchDirs {
		entries, err := os.ReadDir(filepath.Join(root, rel))
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				addSkillFile(filepath.Join(root, rel, entry.Name(), "SKILL.md"))
			}
		}
	}

	err = filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if rel == "." {
				return nil
			}
			if skillSkipDirs[d.Name()] {
				return filepath.SkipDir
			}
			if len(strings.Split(rel, string(filepath.Separator))) > 5 {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == "SKILL.md" {
			addSkillFile(path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no SKILL.md found")
	}

	names := map[string]bool{}
	for path := range paths {
		name, valid, err := parseSkillFrontmatterName(path)
		if err != nil {
			return nil, err
		}
		if !valid {
			// A SKILL.md that the installer might accept but this conservative
			// parser cannot prove valid must disable deletion for the source.
			return nil, fmt.Errorf("invalid or unsupported skill frontmatter in %s", path)
		}
		names[name] = true
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no valid skill frontmatter found")
	}
	result := make([]string, 0, len(names))
	for name := range names {
		result = append(result, name)
	}
	sort.Strings(result)
	return result, nil
}

// parseSkillFrontmatterName uses a real YAML parser so comments, quoted keys,
// whitespace variants, and folded descriptions cannot be misread as a different
// skill name. Any invalid result disables deletion for the whole source.
func parseSkillFrontmatterName(path string) (string, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false, err
	}
	text := strings.TrimPrefix(string(data), "\uFEFF")
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return "", false, nil
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return "", false, nil
	}

	var metadata struct {
		Name        any `yaml:"name"`
		Description any `yaml:"description"`
	}
	if err := yaml.Unmarshal([]byte(strings.Join(lines[1:end], "\n")), &metadata); err != nil {
		return "", false, fmt.Errorf("parse skill frontmatter %s: %w", path, err)
	}
	name, nameOK := metadata.Name.(string)
	_, descriptionOK := metadata.Description.(string)
	if !nameOK || !descriptionOK || name == "" {
		return "", false, nil
	}
	return name, true, nil
}
