package sourcecache

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func enableInstaller(t *testing.T) {
	t.Helper()
	stub := t.TempDir()
	exe := "'" + strings.ReplaceAll(os.Args[0], "'", "'\\''") + "'"
	script := "#!/bin/sh\nexport AGENT_ENV_TEST_INSTALLER=1\nexec " + exe + " -test.run=^TestCacheInstallerHelper$ -- \"$@\"\n"
	if err := os.WriteFile(filepath.Join(stub, "npx"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", stub+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// Offline npx skills stand-in: a real shallow clone followed by copying only
// skill directories. The production path is verified separately with npx.
func TestCacheInstallerHelper(t *testing.T) {
	if os.Getenv("AGENT_ENV_TEST_INSTALLER") != "1" {
		return
	}
	var args []string
	for i, arg := range os.Args {
		if arg == "--" {
			args = os.Args[i+1:]
			break
		}
	}
	if len(args) < 4 {
		t.Fatal("missing source input")
	}
	cwd, _ := os.Getwd()
	s, err := Parse(args[3], cwd)
	if err != nil {
		t.Fatal(err)
	}
	root := args[3]
	if !s.Local {
		root, err = os.MkdirTemp(os.Getenv("TMPDIR"), "installer-clone-")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(root)
		clone := []string{"clone", "--depth", "1"}
		if s.Ref != "" {
			clone = append(clone, "--branch", s.Ref)
		}
		clone = append(clone, "--", s.URL, root)
		cmd := exec.Command("git", clone...)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("clone: %v %s", err, output)
		}
		root = filepath.Join(root, s.Subdir)
	}
	var dirs []string
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if !d.IsDir() && d.Name() == "SKILL.md" {
			dirs = append(dirs, filepath.Dir(path))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(dirs) == 0 {
		t.Fatal("no skills found")
	}
	for _, dir := range dirs {
		name := "test-skill"
		if dir != root {
			name = filepath.Base(dir)
		}
		if err := copyFixture(dir, filepath.Join(cwd, ".agents", "skills", name)); err != nil {
			t.Fatal(err)
		}
	}
}

func copyFixture(src, dest string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() == ".git" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dest, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		from, err := os.Open(path)
		if err != nil {
			return err
		}
		defer from.Close()
		to, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, st.Mode().Perm())
		if err != nil {
			return err
		}
		_, err = io.Copy(to, from)
		closeErr := to.Close()
		if err != nil {
			return err
		}
		return closeErr
	})
}
