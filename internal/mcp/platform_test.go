package mcp

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestMCPOSSelection(t *testing.T) {
	f := newFixture(t)
	other := "darwin"
	if runtime.GOOS == other {
		other = "linux"
	}
	body := ""
	for _, kind := range []string{"global", "profile", "named"} {
		for _, platform := range []struct{ label, os string }{{"host", runtime.GOOS}, {"other", other}} {
			name := kind + "-" + platform.label
			body += fmt.Sprintf("[[servers]]\nname = %q\ncommand = %q\nagents = [\"codex\", \"pi\", \"omp\", \"opencode\", \"trae\"]\nos = [%q]\n", name, name+"-command", platform.os)
			if kind != "named" {
				profile := "base"
				if kind == "global" {
					profile = "global"
				}
				body += fmt.Sprintf("profiles = [%q]\n", profile)
			}
		}
	}
	f.writeManifest(body)
	repo := "profiles = [\"base\"]\nnames = [\"named-host\", \"named-other\"]\nagents = [\"codex\", \"pi\", \"omp\", \"opencode\", \"trae\"]\n"
	for _, platform := range []struct{ label, os string }{{"host", runtime.GOOS}, {"other", other}} {
		repo += fmt.Sprintf("[[servers]]\nname = %q\ncommand = %q\nos = [%q]\n", "inline-"+platform.label, "inline-"+platform.label+"-command", platform.os)
	}
	f.writeRepo(repo)
	out, _, err := f.run(Filters{Command: CmdDryRun})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"global-host", "profile-host", "named-host", "inline-host"} {
		assertContains(t, out, name)
	}
	assertNotContains(t, out, "-other")
	if _, _, err := f.run(Filters{Command: CmdApply, NonInteractive: true}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		filepath.Join(f.home, ".codex", "config.toml"),
		filepath.Join(f.home, ".pi", "agent", "mcp.json"),
		filepath.Join(f.home, ".omp", "agent", "mcp.json"),
		filepath.Join(f.home, ".config", "opencode", "opencode.jsonc"),
		filepath.Join(f.home, ".trae", "traecli.yaml"),
	} {
		content := readFile(t, path)
		assertContains(t, content, "global-host")
		assertNotContains(t, content, "-other")
	}
	for _, rel := range []string{".codex/config.toml", ".pi/mcp.json", ".omp/mcp.json", ".opencode/opencode.jsonc", ".trae/traecli.yaml"} {
		content := readFile(t, filepath.Join(f.dir, rel))
		for _, name := range []string{"profile-host", "named-host", "inline-host"} {
			assertContains(t, content, name)
		}
		assertNotContains(t, content, "-other")
	}
	out, _, err = f.run(Filters{Command: CmdDryRun, NoRepo: true})
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, out, "global-host")
	assertNotContains(t, out, "-other")
	assertNotContains(t, out, "inline-host")
	assertNotContains(t, out, "profile-host")
}

func TestMCPOSUpsertAndGlobalCleanup(t *testing.T) {
	for _, agent := range []string{"codex", "trae", "opencode", "pi", "omp"} {
		t.Run(agent, func(t *testing.T) {
			f := newFixture(t)
			other := "darwin"
			if runtime.GOOS == other {
				other = "linux"
			}
			body := fmt.Sprintf("[[servers]]\nname = \"host\"\ncommand = \"host-command\"\nagents = [%q]\nprofiles = [\"global\"]\nos = [%q]\n[[servers]]\nname = \"other\"\ncommand = \"other-command\"\nagents = [%q]\nprofiles = [\"global\"]\nos = [%q]\n", agent, runtime.GOOS, agent, other)
			f.writeManifest(body)
			input := "# retained\n"
			if agent == "trae" {
				input = "model: retained\n"
			} else if agent == "opencode" || agent == "pi" || agent == "omp" {
				input = `{"custom":"retained"}`
			}
			opts := f.opts
			opts.Stdin = strings.NewReader(input)
			filters := Filters{Command: CmdUpsertStdin, Agents: []string{agent}, AgentSeen: true}
			out, _, err := f.runWith(opts, filters)
			if err != nil {
				t.Fatal(err)
			}
			assertContains(t, out, "host-command")
			assertContains(t, out, "retained")
			assertNotContains(t, out, "other-command")
			f.writeManifest(strings.ReplaceAll(body, fmt.Sprintf("os = [%q]", runtime.GOOS), fmt.Sprintf("os = [%q]", other)))
			opts.Stdin = strings.NewReader(out)
			out, _, err = f.runWith(opts, filters)
			if err != nil {
				t.Fatal(err)
			}
			assertContains(t, out, "retained")
			assertNotContains(t, out, "host-command")
			assertNotContains(t, out, "other-command")
		})
	}

	f := newFixture(t)
	other := "darwin"
	if runtime.GOOS == other {
		other = "linux"
	}
	body := fmt.Sprintf("[[servers]]\nname = \"host\"\ncommand = \"host-command\"\nagents = [\"codex\", \"claude-code\"]\nprofiles = [\"global\"]\nos = [%q]\n", runtime.GOOS)
	f.writeManifest(body)
	f.write(f.claude, `{"custom":"retained","mcpServers":{}}`)
	f.write(filepath.Join(f.home, ".codex", "config.toml"), "# retained\n")
	for _, excluded := range []bool{false, true} {
		if excluded {
			f.writeManifest(strings.ReplaceAll(body, fmt.Sprintf("os = [%q]", runtime.GOOS), fmt.Sprintf("os = [%q]", other)))
		}
		if _, _, err := f.run(Filters{Command: CmdApply, NonInteractive: true, NoRepo: true}); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{f.claude, filepath.Join(f.home, ".codex", "config.toml")} {
			content := readFile(t, path)
			assertContains(t, content, "retained")
			if strings.Contains(content, "host-command") == excluded {
				t.Fatalf("OS selection must replace stale global MCP configuration: %s", content)
			}
		}
	}
}
