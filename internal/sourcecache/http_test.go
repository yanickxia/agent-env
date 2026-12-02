package sourcecache

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestHTTPArtifactsCacheFilesAndExecutableScripts(t *testing.T) {
	for _, format := range []string{"md", "zip", "tar.gz"} {
		t.Run(format, func(t *testing.T) {
			enableInstaller(t)
			var payload []byte
			switch format {
			case "md":
				payload = []byte("skill contents")
			case "zip":
				var buf bytes.Buffer
				w := zip.NewWriter(&buf)
				for name, body := range map[string]string{"SKILL.md": "skill contents", "bin/run": "script contents"} {
					h := &zip.FileHeader{Name: name, Method: zip.Deflate}
					h.SetMode(0o755)
					f, err := w.CreateHeader(h)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := io.WriteString(f, body); err != nil {
						t.Fatal(err)
					}
				}
				if err := w.Close(); err != nil {
					t.Fatal(err)
				}
				payload = buf.Bytes()
			case "tar.gz":
				var buf bytes.Buffer
				gz := gzip.NewWriter(&buf)
				w := tar.NewWriter(gz)
				for name, body := range map[string]string{"SKILL.md": "skill contents", "bin/run": "script contents"} {
					if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body))}); err != nil {
						t.Fatal(err)
					}
					if _, err := io.WriteString(w, body); err != nil {
						t.Fatal(err)
					}
				}
				if err := w.Close(); err != nil {
					t.Fatal(err)
				}
				if err := gz.Close(); err != nil {
					t.Fatal(err)
				}
				payload = buf.Bytes()
			}
			requests, fail := 0, false
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				if fail {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				w.Write(payload)
			}))
			defer server.Close()
			s, err := Parse(server.URL+"/skill."+format, "")
			if err != nil {
				t.Fatal(err)
			}
			cache := Cache{Root: t.TempDir()}
			first, err := cache.Ensure(s, nil, false)
			if err != nil || content(t, first) != "skill contents" {
				t.Fatalf("artifact failed: %v", err)
			}
			if format != "md" {
				st, err := os.Stat(filepath.Join(first.Path, "test-skill", "bin", "run"))
				if err != nil || st.Mode().Perm()&0o111 == 0 {
					t.Fatalf("script permissions lost: %v", err)
				}
			}
			fail = true
			if _, err := cache.Ensure(s, nil, false); err != nil || requests != 2 {
				t.Fatalf("cache hit contacted HTTP endpoint after initial HEAD+GET: %v requests=%d", err, requests)
			}
			if _, err := cache.Ensure(s, nil, true); err == nil {
				t.Fatal("HTTP failure must fail the update")
			}
			hit, ok, err := cache.Lookup(s)
			if err != nil || !ok || hit.Revision != first.Revision {
				t.Fatal("HTTP failure discarded old snapshot")
			}
		})
	}
}

func TestHTTPUpdateSkipsUnchangedValidator(t *testing.T) {
	enableInstaller(t)
	etag := `"v1"`
	payload := "one"
	getRequests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", etag)
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		getRequests++
		w.Write([]byte(payload))
	}))
	defer server.Close()
	s, err := Parse(server.URL+"/SKILL.md", "")
	if err != nil {
		t.Fatal(err)
	}
	cache := Cache{Root: t.TempDir()}
	first, err := cache.Ensure(s, nil, false)
	if err != nil || !first.Refreshed {
		t.Fatalf("initial HTTP cache fill: %+v %v", first, err)
	}
	unchanged, err := cache.Ensure(s, nil, true)
	if err != nil || unchanged.Refreshed || unchanged.Revision != first.Revision || getRequests != 1 {
		t.Fatalf("unchanged HTTP artifact downloaded again: %+v %v GET=%d", unchanged, err, getRequests)
	}
	etag = `"v2"`
	payload = "two"
	updated, err := cache.Ensure(s, nil, true)
	if err != nil || !updated.Refreshed || updated.Revision == first.Revision || content(t, updated) != "two" || getRequests != 2 {
		t.Fatalf("changed HTTP artifact not refreshed: %+v %v GET=%d", updated, err, getRequests)
	}
}

func TestHTTPUpdateWithoutValidatorFallsBackToDownload(t *testing.T) {
	enableInstaller(t)
	getRequests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		getRequests++
		w.Write([]byte("one"))
	}))
	defer server.Close()
	s, err := Parse(server.URL+"/SKILL.md", "")
	if err != nil {
		t.Fatal(err)
	}
	cache := Cache{Root: t.TempDir()}
	first, err := cache.Ensure(s, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	updated, err := cache.Ensure(s, nil, true)
	if err != nil || !updated.Refreshed || updated.Revision == first.Revision || getRequests != 2 {
		t.Fatalf("missing validator incorrectly skipped download: %+v %v GET=%d", updated, err, getRequests)
	}
}

func TestArchiveCannotEscapeSnapshot(t *testing.T) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	f, err := w.Create("../outside")
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(f, "outside")
	w.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(buf.Bytes()) }))
	defer server.Close()
	s, _ := Parse(server.URL+"/skill.zip", "")
	cache := Cache{Root: t.TempDir()}
	if _, err := cache.Ensure(s, nil, false); err == nil {
		t.Fatal("archive traversal was accepted")
	}
	if _, ok, err := cache.Lookup(s); err != nil || ok {
		t.Fatal("invalid archive was published")
	}
}
