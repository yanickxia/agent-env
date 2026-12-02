package sourcecache

import (
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"time"
)

// upstreamRevision returns a stable upstream identity only when the source can
// prove one. Callers fall back to a full update when this lookup is unsupported
// or fails, so an optimization never hides a possible upstream change.
func upstreamRevision(s Source, env []string) (string, error) {
	if s.Download {
		if !artifactURL(s.URL) {
			return "", nil
		}
		return artifactUpstreamRevision(s.URL)
	}
	return gitUpstreamRevision(s, env)
}

func gitUpstreamRevision(s Source, env []string) (string, error) {
	args := []string{"ls-remote", s.URL}
	if s.Ref == "" {
		args = append(args, "HEAD")
	} else {
		args = append(args, "refs/heads/"+s.Ref, "refs/tags/"+s.Ref, "refs/tags/"+s.Ref+"^{}")
	}
	cmd := exec.Command("git", args...)
	cmd.Env = commandEnv(env)
	output, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git ls-remote %s: %w", s.String(), err)
	}
	refs := map[string]string{}
	for _, line := range strings.Split(string(output), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 {
			refs[fields[1]] = fields[0]
		}
	}
	if s.Ref == "" {
		if revision := refs["HEAD"]; revision != "" {
			return revision, nil
		}
		return "", fmt.Errorf("git ls-remote returned no HEAD for %s", s.String())
	}
	for _, ref := range []string{"refs/heads/" + s.Ref, "refs/tags/" + s.Ref + "^{}", "refs/tags/" + s.Ref} {
		if revision := refs[ref]; revision != "" {
			return revision, nil
		}
	}
	return "", fmt.Errorf("git ls-remote returned no %s for %s", s.Ref, s.String())
}

func artifactUpstreamRevision(raw string) (string, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	req, err := http.NewRequest(http.MethodHead, raw, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HEAD returned HTTP %d", resp.StatusCode)
	}
	etag := strings.TrimSpace(resp.Header.Get("ETag"))
	modified := strings.TrimSpace(resp.Header.Get("Last-Modified"))
	if etag == "" && modified == "" {
		return "", fmt.Errorf("HEAD returned no ETag or Last-Modified")
	}
	return "etag=" + etag + "\nlast-modified=" + modified, nil
}
