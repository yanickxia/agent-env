package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yanickxia/agent-env/internal/sourcecache"
)

func TestCacheSharedByProjectsAndForceUsesLocalSource(t *testing.T) {
	f := newFixture(t)
	f.writeManifest(repoEntry)
	gitLog := filepath.Join(f.dir, "git.log")
	npxLog := filepath.Join(f.dir, "npx.log")
	t.Setenv("NPX_LOG", npxLog)
	t.Setenv("GIT_LOG", gitLog)
	f.write(filepath.Join(f.stub, "git"), "#!/bin/sh\n[ \"$1\" = clone ] || exit 1\nprintf '%s\\n' \"$*\" >> \"$GIT_LOG\"\nfor target do :; done\n/bin/mkdir -p \"$target/.git\"\n")
	if err := os.Chmod(filepath.Join(f.stub, "git"), 0o755); err != nil {
		t.Fatal(err)
	}
	fl := Filters{Command: CmdApply, NonInteractive: true, SkipUnchanged: true}
	for _, name := range []string{"a", "b"} {
		project := filepath.Join(f.dir, name)
		f.write(filepath.Join(project, ".agent-env.toml"), `profiles = ["base"]`)
		opts := f.opts
		opts.ProjectRoot, opts.RepoConfigPath = project, filepath.Join(project, ".agent-env.toml")
		if _, _, err := f.runWith(opts, fl); err != nil {
			t.Fatal(err)
		}
		opts.Force = true
		if _, _, err := f.runWith(opts, fl); err != nil {
			t.Fatal(err)
		}
	}
	if lineCount(t, gitLog) != 1 {
		t.Fatalf("apply/force redownloaded: %s", readFileOrEmpty(t, gitLog))
	}
	if lineCount(t, npxLog) != 4 || strings.Contains(readFileOrEmpty(t, npxLog), "skills add example/ark") {
		t.Fatalf("installer did not use shared local source: %s", readFileOrEmpty(t, npxLog))
	}
}

func TestCacheUpdateInvalidatesGlobalAndProjectStamps(t *testing.T) {
	for _, global := range []bool{true, false} {
		t.Run(map[bool]string{true: "global", false: "project"}[global], func(t *testing.T) {
			f := newFixture(t)
			f.writeRepo(`profiles = ["base"]`)
			manifest, source := repoEntry, "example/ark"
			if global {
				manifest, source = globalEntry, "example/global"
			}
			f.writeManifest(manifest)
			log := filepath.Join(f.dir, "npx.log")
			t.Setenv("NPX_LOG", log)
			fl := Filters{Command: CmdApply, NonInteractive: true, SkipUnchanged: true}
			if _, _, err := f.run(fl); err != nil {
				t.Fatal(err)
			}
			if out, _, err := f.run(fl); err != nil || !strings.Contains(out, "skip (unchanged)") {
				t.Fatalf("stamp did not skip: %s %v", out, err)
			}
			parsed, _ := sourcecache.Parse(source, f.dir)
			cache := sourcecache.Cache{Root: f.opts.CacheDir}
			old, _, _ := cache.Lookup(parsed)
			if _, err := cache.Ensure(parsed, nil, true); err != nil {
				t.Fatal(err)
			}
			if !global {
				out, _, err := f.run(Filters{Command: CmdStatus})
				if err != nil || !strings.Contains(out, "stamp: not installed (or changed)") {
					t.Fatalf("status missed updated cache: %s %v", out, err)
				}
			}
			if out, _, err := f.run(fl); err != nil || strings.Contains(out, "skip (unchanged)") {
				t.Fatalf("updated cache did not reinstall: %s %v", out, err)
			}
			if lineCount(t, log) != 2 {
				t.Fatal("updated cache did not install exactly once")
			}
			lock := &SkillLock{Skills: map[string]skillRecord{"lane": {Source: old.Path, SourceType: "local"}}}
			if got := lock.SkillsFor(source); len(got) != 1 || got[0] != "lane" {
				t.Fatalf("old cached lock lost prune ownership: %v", got)
			}
		})
	}
}

func TestCacheDryRunAndLocalSourceDoNotDownload(t *testing.T) {
	f := newFixture(t)
	f.writeManifest(globalEntry)
	if _, _, err := f.run(Filters{Command: CmdDryRun}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.opts.CacheDir); !os.IsNotExist(err) {
		t.Fatal("dry-run created cache")
	}
	f.writeManifest("[[installs]]\nsource = \"./skills\"\nagents = [\"codex\"]\nprofiles = [\"global\"]\n")
	if _, _, err := f.run(Filters{Command: CmdApply, NonInteractive: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.opts.CacheDir); !os.IsNotExist(err) {
		t.Fatal("local source was cached")
	}
}
