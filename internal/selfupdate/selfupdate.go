// Package selfupdate replaces the running pgbranch binary with a published
// release.
package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

// ReleasesURL is the GitHub releases page of pgbranch.
const ReleasesURL = "https://github.com/ateleris/pgbranch/releases"

const downloadTimeout = 10 * time.Minute

// Source describes where releases are published and which build to pick.
type Source struct {
	URL    string
	GOOS   string
	GOARCH string
}

// DefaultSource returns the source for the current platform.
func DefaultSource() Source {
	return Source{URL: ReleasesURL, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH}
}

// Latest returns the version of the latest release, without a leading "v". It
// follows the redirect of the releases page instead of using the GitHub API,
// which limits anonymous requests.
func (s Source) Latest(ctx context.Context) (string, error) {
	client := &http.Client{
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, s.URL+"/latest", nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to look up the latest release: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	location, err := resp.Location()
	if err != nil {
		return "", fmt.Errorf("failed to look up the latest release: unexpected response %s", resp.Status)
	}
	tag := path.Base(location.Path)
	if !semver.IsValid(tag) {
		return "", fmt.Errorf("failed to look up the latest release: no version in %s", location)
	}
	return strings.TrimPrefix(tag, "v"), nil
}

// Download returns the pgbranch binary of the given release, after verifying
// the archive against the release's checksums.
func (s Source) Download(ctx context.Context, version string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()

	ext, binary := ".tar.gz", "pgbranch"
	if s.GOOS == "windows" {
		ext, binary = ".zip", "pgbranch.exe"
	}
	name := fmt.Sprintf("pgbranch_%s_%s_%s%s", version, s.GOOS, s.GOARCH, ext)
	base := s.URL + "/download/v" + version + "/"

	checksums, err := get(ctx, base+"checksums.txt")
	if err != nil {
		return nil, err
	}
	want := ""
	for line := range strings.Lines(string(checksums)) {
		if fields := strings.Fields(line); len(fields) == 2 && fields[1] == name {
			want = fields[0]
		}
	}
	if want == "" {
		return nil, fmt.Errorf("release %s has no build for %s/%s", version, s.GOOS, s.GOARCH)
	}

	archive, err := get(ctx, base+name)
	if err != nil {
		return nil, err
	}
	if sum := sha256.Sum256(archive); hex.EncodeToString(sum[:]) != want {
		return nil, fmt.Errorf("checksum of %s does not match", name)
	}

	if ext == ".zip" {
		return fromZip(archive, binary)
	}
	return fromTarGz(archive, binary)
}

func get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download of %s failed: %s", url, resp.Status)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("download of %s failed: %w", url, err)
	}
	return body, nil
}

func fromTarGz(archive []byte, name string) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, fmt.Errorf("failed to read archive: %w", err)
	}
	for r := tar.NewReader(gz); ; {
		header, err := r.Next()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("archive does not contain %s", name)
		}
		if err != nil {
			return nil, fmt.Errorf("failed to read archive: %w", err)
		}
		if header.Name == name {
			return io.ReadAll(r)
		}
	}
}

func fromZip(archive []byte, name string) ([]byte, error) {
	r, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, fmt.Errorf("failed to read archive: %w", err)
	}
	f, err := r.Open(name)
	if err != nil {
		return nil, fmt.Errorf("archive does not contain %s", name)
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(f)
}

// Replace swaps the executable at target for binary. The old file stays in
// place until the new one is completely written.
func Replace(target string, binary []byte) (err error) {
	info, err := os.Stat(target)
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(target), ".pgbranch-update-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()

	if _, err := tmp.Write(binary); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), info.Mode().Perm()); err != nil {
		return err
	}

	if runtime.GOOS != "windows" {
		return os.Rename(tmp.Name(), target)
	}

	// Windows does not allow overwriting a running executable, but it can be
	// renamed. The leftover is removed by the next update.
	old := target + ".old"
	_ = os.Remove(old)
	if err := os.Rename(target, old); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), target); err != nil {
		return errors.Join(err, os.Rename(old, target))
	}
	return nil
}
