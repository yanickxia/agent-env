package config

import (
	"reflect"
	"strings"
	"testing"
)

func TestEntryOSParsing(t *testing.T) {
	for _, tc := range []struct {
		name, field, wantErr string
		want                 []string
	}{
		{name: "omitted", want: []string{}},
		{name: "empty", field: `os = []`, want: []string{}},
		{name: "scalar", field: `os = "darwin"`, want: []string{"darwin"}},
		{name: "multiple", field: `os = ["linux", "darwin", "windows"]`, want: []string{"linux", "darwin", "windows"}},
		{name: "trim and dedupe", field: `os = [" linux ", "darwin", "linux"]`, want: []string{"linux", "darwin"}},
		{name: "macos alias", field: `os = ["macos"]`, wantErr: "macOS uses darwin"},
		{name: "typo", field: `os = ["linxu"]`, wantErr: "unsupported os"},
		{name: "case", field: `os = ["Linux"]`, wantErr: "unsupported os"},
		{name: "blank scalar", field: `os = ""`, wantErr: "unsupported os"},
		{name: "blank element", field: `os = ["linux", " "]`, wantErr: "unsupported os"},
		{name: "number", field: `os = 1`, wantErr: `"os" must be`},
		{name: "mixed array", field: `os = ["linux", 1]`, wantErr: `"os" must be`},
		{name: "table", field: `os = { linux = true }`, wantErr: `"os" must be`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, domain := range []string{"installs", "servers"} {
				body := "[[" + domain + "]]\nname = \"example\"\n" + tc.field + "\n"
				if domain == "installs" {
					body += "source = \"example/skills\"\n"
				}
				var got []string
				var err error
				if domain == "installs" {
					var entries []Install
					entries, err = parseBody(t, body)
					if err == nil {
						got = entries[0].OS
					}
				} else {
					var entries []Server
					entries, err = parseServersBody(t, body, nil, nil)
					if err == nil {
						got = entries[0].OS
					}
				}
				if tc.wantErr != "" {
					if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
						t.Fatalf("%s: expected %q, got %v", domain, tc.wantErr, err)
					}
				} else if err != nil || !reflect.DeepEqual(got, tc.want) {
					t.Fatalf("%s: os=%v want=%v err=%v", domain, got, tc.want, err)
				}

				path := writeRepo(t, body)
				cfg, _, err := LoadRepoConfig(path)
				if tc.wantErr != "" {
					if err == nil || !strings.Contains(err.Error(), tc.wantErr) || !strings.Contains(err.Error(), path) {
						t.Fatalf("inline %s: expected error with config path, got %v", domain, err)
					}
					continue
				}
				if err != nil {
					t.Fatal(err)
				}
				got = nil
				if domain == "installs" {
					got = cfg.Installs[0].OS
				} else {
					got = cfg.Servers[0].OS
				}
				if !reflect.DeepEqual(got, tc.want) {
					t.Fatalf("inline %s: os=%v want=%v", domain, got, tc.want)
				}
			}
		})
	}
}

func TestMatchesOS(t *testing.T) {
	for _, goos := range []string{"linux", "darwin", "windows"} {
		if !MatchesOS(nil, goos) || !MatchesOS([]string{}, goos) {
			t.Fatalf("omitted or empty os must allow %s", goos)
		}
		for _, allowed := range []string{"linux", "darwin", "windows"} {
			if MatchesOS([]string{allowed}, goos) != (allowed == goos) {
				t.Fatalf("os=%s must only match %s", allowed, allowed)
			}
		}
		if MatchesOS([]string{"linux", "darwin"}, goos) != (goos != "windows") {
			t.Fatalf("multiple os allowlist matched %s incorrectly", goos)
		}
	}
}
