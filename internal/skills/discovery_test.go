package skills

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func writeRawSkill(t *testing.T, root, rel, body string) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeTestSkill(t *testing.T, root, rel, name string) {
	t.Helper()
	writeRawSkill(t, root, rel, "---\nname: "+name+"\ndescription: test skill\n---\n")
}

func TestDiscoverSkillNames(t *testing.T) {
	root := t.TempDir()
	writeTestSkill(t, root, "SKILL.md", "root-skill")
	writeTestSkill(t, root, "skills/nested/SKILL.md", `"nested-skill"`)
	writeTestSkill(t, root, "group/deep/SKILL.md", "'deep-skill'")
	writeTestSkill(t, root, "node_modules/ignored/SKILL.md", "ignored")
	writeTestSkill(t, root, "a/b/c/d/e/f/SKILL.md", "too-deep")

	got, err := discoverSkillNames(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"deep-skill", "nested-skill", "root-skill"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("names = %v, want %v", got, want)
	}
}

func TestDiscoverSkillNamesFailsClosedOnUnsupportedName(t *testing.T) {
	root := t.TempDir()
	writeTestSkill(t, root, "valid/SKILL.md", "valid")
	writeTestSkill(t, root, "multiline/SKILL.md", "[not-a-string]")

	if _, err := discoverSkillNames(root); err == nil {
		t.Fatal("expected unsupported name to fail discovery")
	}
}

func TestDiscoverSkillNamesRejectsEmptySource(t *testing.T) {
	if _, err := discoverSkillNames(t.TempDir()); err == nil {
		t.Fatal("expected empty source to fail discovery")
	}
}

func TestDiscoverSkillNamesParsesYAMLForms(t *testing.T) {
	root := t.TempDir()
	writeRawSkill(t, root, "spaced/SKILL.md", "---\nname : spaced\ndescription: test\n---\n")
	writeRawSkill(t, root, "quoted/SKILL.md", "---\n\"name\": quoted\ndescription: test\n---\n")
	writeRawSkill(t, root, "tabbed/SKILL.md", "---\nname: tabbed\t# comment\ndescription: test\n---\n")
	writeRawSkill(t, root, "indented/SKILL.md", "  ---\n  name: indented\n  description: test\n  ---\n")
	got, err := discoverSkillNames(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"indented", "quoted", "spaced", "tabbed"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("names = %v, want %v", got, want)
	}
}

func TestDiscoverSkillNamesFailsClosedWithoutFrontmatter(t *testing.T) {
	root := t.TempDir()
	writeTestSkill(t, root, "valid/SKILL.md", "valid")
	writeRawSkill(t, root, "other/SKILL.md", "name: foo\ndescription: test\n")
	if _, err := discoverSkillNames(root); err == nil {
		t.Fatal("unparsed SKILL.md must disable discovery instead of being treated as deleted")
	}
}

func TestDiscoverSkillNamesFailsClosedOnPluginManifest(t *testing.T) {
	root := t.TempDir()
	writeTestSkill(t, root, "valid/SKILL.md", "valid")
	writeRawSkill(t, root, "a/b/c/d/e/f/deep/SKILL.md", "---\nname: deep\ndescription: plugin skill\n---\n")
	writeRawSkill(t, root, ".claude-plugin/plugin.json", `{"name":"plugin","skills":["./a/b/c/d/e/f/deep/SKILL.md"]}`)
	if _, err := discoverSkillNames(root); err == nil {
		t.Fatal("plugin manifests must disable automatic depth-limited discovery")
	}
}

func TestDiscoverSkillNamesFailsClosedOnSkillsShManifest(t *testing.T) {
	root := t.TempDir()
	writeTestSkill(t, root, "valid/SKILL.md", "valid")
	writeRawSkill(t, root, "a/b/c/d/e/f/deep/SKILL.md", "---\nname: deep\ndescription: explicit skill\n---\n")
	writeRawSkill(t, root, "skills.sh.json", `{"paths":["./a/b/c/d/e/f"]}`)
	if _, err := discoverSkillNames(root); err == nil {
		t.Fatal("skills.sh.json must disable automatic depth-limited discovery")
	}
}
