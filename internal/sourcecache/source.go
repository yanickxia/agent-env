// Package sourcecache stores current per-source skill copies shared by projects.
package sourcecache

import (
	"crypto/sha256"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type Source struct {
	URL      string `json:"url"`
	Ref      string `json:"ref,omitempty"`
	Subdir   string `json:"subdir,omitempty"`
	Raw      string `json:"input,omitempty"`
	Download bool   `json:"download,omitempty"`
	Local    bool   `json:"-"`
}

var shorthand = regexp.MustCompile(`^[^/:@]+/[^/:@]+(?:/.*)?$`)

// Parse keeps local directories live, and normalizes remote repositories so
// owner/repo and its HTTPS URL share one cache (including their subdirectories).
func Parse(input, cwd string) (Source, error) {
	s := Source{URL: input, Raw: input}
	if filepath.IsAbs(input) || input == "." || input == ".." || strings.HasPrefix(input, "./") || strings.HasPrefix(input, "../") {
		s.Local = true
		return s, nil
	}
	if !strings.Contains(input, ":") {
		if st, err := os.Stat(filepath.Join(cwd, input)); err == nil && st.IsDir() {
			s.Local = true
			return s, nil
		}
	}
	input = strings.TrimPrefix(input, "github:")
	if strings.HasPrefix(input, "gitlab:") {
		input = "https://gitlab.com/" + strings.TrimPrefix(input, "gitlab:")
	}
	if i := strings.IndexByte(input, '#'); i >= 0 {
		s.Ref, input = input[i+1:], input[:i]
	}
	if shorthand.MatchString(input) {
		parts := strings.SplitN(strings.TrimSuffix(input, "/"), "/", 3)
		s.URL = "https://github.com/" + parts[0] + "/" + strings.TrimSuffix(parts[1], ".git") + ".git"
		if len(parts) == 3 {
			s.Subdir = parts[2]
		}
	} else if u, err := url.Parse(input); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		p := strings.Split(strings.Trim(u.Path, "/"), "/")
		lower := strings.ToLower(u.Path)
		s.Download = artifactURL(input) || strings.Contains(lower, "/.well-known/") || u.Hostname() == "skills.sh" || len(p) < 2
		if !s.Download {
			marker := -1
			for i, part := range p {
				if part == "tree" && i >= 2 {
					marker = i
					break
				}
			}
			if marker >= 0 && marker+1 < len(p) {
				repoParts := p[:marker]
				if repoParts[len(repoParts)-1] == "-" {
					repoParts = repoParts[:len(repoParts)-1]
				}
				u.Path = "/" + strings.Join(repoParts, "/")
				s.Ref = p[marker+1]
				s.Subdir = strings.Join(p[marker+2:], "/")
			}
			u.Path = strings.TrimSuffix(strings.TrimSuffix(u.Path, "/"), ".git") + ".git"
		}
		s.URL = u.String()
	} else {
		s.URL = input
	}
	if strings.Contains(s.Subdir, "\\") || filepath.IsAbs(s.Subdir) || s.Subdir == ".." || strings.HasPrefix(filepath.Clean(s.Subdir), ".."+string(filepath.Separator)) {
		return Source{}, fmt.Errorf("unsafe source subdirectory: %s", s.Subdir)
	}
	return s, nil
}

func (s Source) key() string {
	identity := s.URL + "\n" + s.Ref
	if s.Subdir != "" {
		identity += "\n" + s.Subdir
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(identity)))
}

func (s Source) legacyKey() string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s.URL+"\n"+s.Ref))) }

// ID distinguishes normalized repository/ref/subdirectory selections.
func (s Source) ID() string { return s.key() }

func (s Source) installerInput() (string, bool) {
	if s.Subdir == "" {
		return s.String(), true
	}
	parsed, err := Parse(s.Raw, "")
	if err == nil && parsed.URL == s.URL && parsed.Ref == s.Ref && parsed.Subdir == s.Subdir {
		return s.Raw, true
	}
	return "", false
}
