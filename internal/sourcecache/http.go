package sourcecache

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const maxDownload = 256 << 20
const maxExpanded = 512 << 20

func artifactURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	p := strings.ToLower(u.Path)
	return strings.HasSuffix(p, ".md") || strings.HasSuffix(p, ".zip") || strings.HasSuffix(p, ".tgz") || strings.HasSuffix(p, ".tar.gz") || strings.HasSuffix(p, ".tar") || u.Hostname() == "raw.githubusercontent.com" || u.Hostname() == "codeload.github.com" || u.Hostname() == "objects.githubusercontent.com"
}

// downloadArtifact handles ordinary file URLs without relying on skills CLI's
// host-specific URL classification. Other providers still use that installer.
func downloadArtifact(raw, content string) error {
	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Get(raw)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download returned HTTP %d", resp.StatusCode)
	}
	if err := os.MkdirAll(content, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(content), ".artifact-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	n, err := io.Copy(f, io.LimitReader(resp.Body, maxDownload+1))
	if err != nil {
		return err
	}
	if n > maxDownload {
		return fmt.Errorf("download exceeds %d bytes", maxDownload)
	}
	if _, err := f.Seek(0, 0); err != nil {
		return err
	}
	var header [512]byte
	nh, _ := f.Read(header[:])
	if _, err := f.Seek(0, 0); err != nil {
		return err
	}
	u, _ := url.Parse(raw)
	p := strings.ToLower(u.Path)
	switch {
	case strings.HasSuffix(p, ".zip") || nh >= 4 && string(header[:2]) == "PK":
		reader, err := zip.NewReader(f, n)
		if err != nil {
			return err
		}
		var total uint64
		for _, file := range reader.File {
			dest, err := archivePath(content, file.Name)
			if err != nil {
				return err
			}
			if file.FileInfo().IsDir() {
				if err := os.MkdirAll(dest, 0o755); err != nil {
					return err
				}
				continue
			}
			if !file.Mode().IsRegular() {
				return fmt.Errorf("unsupported archive entry: %s", file.Name)
			}
			if file.UncompressedSize64 > maxExpanded-total {
				return fmt.Errorf("expanded archive exceeds %d bytes", maxExpanded)
			}
			total += file.UncompressedSize64
			r, err := file.Open()
			if err != nil {
				return err
			}
			err = writeArtifact(dest, r, file.Mode().Perm())
			r.Close()
			if err != nil {
				return err
			}
		}
	case strings.HasSuffix(p, ".tar") || strings.HasSuffix(p, ".tgz") || strings.HasSuffix(p, ".tar.gz") || nh >= 2 && header[0] == 0x1f && header[1] == 0x8b:
		var r io.Reader = f
		if nh >= 2 && header[0] == 0x1f && header[1] == 0x8b {
			gz, err := gzip.NewReader(f)
			if err != nil {
				return err
			}
			defer gz.Close()
			r = gz
		}
		reader := tar.NewReader(r)
		var total int64
		for {
			h, err := reader.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
			dest, err := archivePath(content, h.Name)
			if err != nil {
				return err
			}
			switch h.Typeflag {
			case tar.TypeDir:
				if err := os.MkdirAll(dest, 0o755); err != nil {
					return err
				}
			case tar.TypeReg, tar.TypeRegA:
				if h.Size < 0 || h.Size > maxExpanded-total {
					return fmt.Errorf("expanded archive exceeds %d bytes", maxExpanded)
				}
				total += h.Size
				if err := writeArtifact(dest, reader, os.FileMode(h.Mode)&0o777); err != nil {
					return err
				}
			default:
				return fmt.Errorf("unsupported archive entry: %s", h.Name)
			}
		}
	default:
		return writeArtifact(filepath.Join(content, "SKILL.md"), f, 0o644)
	}
	return nil
}

func archivePath(root, name string) (string, error) {
	clean := path.Clean(name)
	if strings.Contains(name, "\\") || strings.Contains(name, ":") || path.IsAbs(name) || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("unsafe archive path: %s", name)
	}
	return filepath.Join(root, filepath.FromSlash(clean)), nil
}

func writeArtifact(dest string, r io.Reader, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}
