package inventory

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInventoryOSSelection(t *testing.T) {
	f := newLsFixture(t)
	other := "darwin"
	if runtime.GOOS == other {
		other = "linux"
	}
	f.write(f.repo, "profiles = [\"base\"]\nagents = [\"codex\"]\n")
	body := ""
	for _, profile := range []string{"global", "base"} {
		for _, platform := range []struct{ label, os string }{{"host", runtime.GOOS}, {"other", other}} {
			name := profile + "-" + platform.label
			body += fmt.Sprintf("[[installs]]\nsource = %q\nagents = [\"codex\"]\nskills = [%q]\nprofiles = [%q]\nos = [%q]\n[[servers]]\nname = %q\ncommand = \"mcp\"\nagents = [\"codex\"]\nprofiles = [%q]\nos = [%q]\n", "example/"+name, name+"-skill", profile, platform.os, name+"-server", profile, platform.os)
		}
	}
	f.write(f.manifest, body)
	if err := f.run(Filters{Declared: true, Providers: []string{"codex"}}); err != nil {
		t.Fatal(err)
	}
	out := f.stdout()
	for _, name := range []string{"global-host-skill", "global-host-server", "base-host-skill", "base-host-server"} {
		if !strings.Contains(out, name) {
			t.Fatalf("missing enabled declaration %s: %s", name, out)
		}
	}
	if strings.Contains(out, "-other-") {
		t.Fatalf("excluded entries must not appear as declarations: %s", out)
	}
	f.installSkill(filepath.Join(f.dir, ".agents", "skills"), "base-other-skill")
	if err := f.run(Filters{Declared: true, Providers: []string{"codex"}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.stdout(), "base-other-skill") || !strings.Contains(f.stdout(), "no active declaration") {
		t.Fatalf("installed OS-excluded skill must remain visible as stale: %s", f.stdout())
	}
}
