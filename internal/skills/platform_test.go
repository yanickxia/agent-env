package skills

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSkillsOSSelection(t *testing.T) {
	f := newFixture(t)
	other := "darwin"
	if runtime.GOOS == other {
		other = "linux"
	}
	body := `[[installs]]
source = "example/common"
agents = ["codex"]
skills = ["common"]
profiles = ["global"]
`
	for _, scope := range []string{"global", "profile", "named"} {
		for _, platform := range []struct{ label, os string }{{"host", runtime.GOOS}, {"other", other}} {
			name := scope + "-" + platform.label
			profileField := ""
			if scope == "global" {
				profileField = "profiles = [\"global\"]\n"
			} else if scope == "profile" {
				profileField = "profiles = [\"base\"]\n"
			}
			body += fmt.Sprintf("\n[[installs]]\nname = %q\nsource = %q\nagents = [\"codex\"]\nskills = [%q]\n%sos = [%q]\n", name, "example/"+name, name, profileField, platform.os)
			if platform.label == "other" {
				body += "post_install = [\"exit 17\"]\n"
			}
		}
	}
	f.writeManifest(body)
	repo := "profiles = [\"base\"]\nnames = [\"named-host\", \"named-other\"]\nagents = [\"codex\"]\n"
	for _, platform := range []struct{ label, os string }{{"host", runtime.GOOS}, {"other", other}} {
		repo += fmt.Sprintf("\n[[installs]]\nsource = %q\nskills = [%q]\nos = [%q]\n", "./inline-"+platform.label, "inline-"+platform.label, platform.os)
		if platform.label == "other" {
			repo += "post_install = [\"exit 17\"]\n"
		}
	}
	f.writeRepo(repo)
	log := filepath.Join(f.dir, "npx.log")
	t.Setenv("NPX_LOG", log)
	for _, cmd := range []string{CmdDryRun, CmdApply, CmdResolve, CmdStatus} {
		out, errb, err := f.run(Filters{Command: cmd, NonInteractive: true, SkipUnchanged: cmd == CmdApply, AllowHooks: cmd == CmdApply || cmd == CmdDryRun})
		if err != nil {
			t.Fatalf("%s: %v (stderr=%s)", cmd, err, errb)
		}
		for _, name := range []string{"profile-host", "named-host", "inline-host"} {
			if !strings.Contains(out, name) {
				t.Fatalf("%s missed %s: %s", cmd, name, out)
			}
		}
		if cmd == CmdApply || cmd == CmdDryRun {
			if !strings.Contains(out, "example/common") || !strings.Contains(out, "global-host") {
				t.Fatalf("%s missed enabled global installs: %s", cmd, out)
			}
		}
		for _, source := range []string{"example/global-other", "example/profile-other", "example/named-other", "/inline-other"} {
			if strings.Contains(out, source) || strings.Contains(errb, "post_install") {
				t.Fatalf("%s processed an excluded entry or hook: %s %s", cmd, out, errb)
			}
		}
	}
	if lineCount(t, log) != 5 || strings.Contains(readFileOrEmpty(t, log), "-other") || strings.Contains(readFileOrEmpty(t, f.state), "-other") {
		t.Fatalf("excluded entries must not install or write stamps: log=%s state=%s", readFileOrEmpty(t, log), readFileOrEmpty(t, f.state))
	}
	out, _, err := f.run(Filters{Command: CmdDryRun, NoRepo: true})
	if err != nil || strings.Contains(out, "-other") || strings.Contains(out, "profile-host") || !strings.Contains(out, "global-host") {
		t.Fatalf("--no-repo OS selection: %s %v", out, err)
	}
}

func TestExcludedSkillsNeedNoInstaller(t *testing.T) {
	f := newFixture(t)
	other := "darwin"
	if runtime.GOOS == other {
		other = "linux"
	}
	f.writeManifest(fmt.Sprintf("[[installs]]\nsource = \"example/excluded\"\nagents = [\"codex\"]\nprofiles = [\"global\"]\nos = [%q]\npost_install = [\"exit 17\"]\n", other))
	t.Setenv("PATH", t.TempDir())
	if _, _, err := f.run(Filters{Command: CmdApply, NonInteractive: true}); err != nil {
		t.Fatalf("excluded skill must not require node, npx or a hook shell: %v", err)
	}
}

func TestPruneUsesOSSelection(t *testing.T) {
	for _, global := range []bool{false, true} {
		t.Run(fmt.Sprint(global), func(t *testing.T) {
			f := newFixture(t)
			other := "darwin"
			if runtime.GOOS == other {
				other = "linux"
			}
			profile := "base"
			root, scope := f.dir, "project:"+f.dir
			if global {
				profile, root, scope = "global", f.home, "user"
			}
			f.writeRepo(`profiles = ["base"]`)
			body := ""
			for _, platform := range []struct{ label, os string }{{"host", runtime.GOOS}, {"other", other}} {
				body += fmt.Sprintf("[[installs]]\nsource = %q\nagents = [\"codex\"]\nskills = [%q]\nprofiles = [%q]\nos = [%q]\n", "example/"+platform.label, platform.label, profile, platform.os)
			}
			f.writeManifest(body)
			store := filepath.Join(root, ".agents", "skills")
			mkdirs(t, store, "host", "other")
			writeLockFile(t, LockPath(f.home, f.dir, global), map[string][]string{"example/host": {"host"}, "example/other": {"other"}})
			f.write(f.state, "example/host\t"+scope+"\tOLD\nexample/other\t"+scope+"\tOLD\n")
			opts := f.opts
			opts.Prune = true
			for _, cmd := range []string{CmdDryRun, CmdApply} {
				out, _, err := f.runWith(opts, Filters{Command: cmd, NonInteractive: true, NoRepo: global, Agents: []string{"opencode"}, AgentSeen: true})
				if err != nil {
					t.Fatal(err)
				}
				mustExist(t, filepath.Join(store, "host"))
				if cmd == CmdDryRun {
					mustExist(t, filepath.Join(store, "other"))
					if !strings.Contains(out, "prune: other") {
						t.Fatalf("excluded skill missing from prune preview: %s", out)
					}
				} else {
					mustNotExist(t, filepath.Join(store, "other"))
					if strings.Contains(readFileOrEmpty(t, f.state), "example/other") || !strings.Contains(readFileOrEmpty(t, f.state), "example/host") {
						t.Fatal("prune did not preserve only the active OS stamp")
					}
				}
			}
		})
	}
}
