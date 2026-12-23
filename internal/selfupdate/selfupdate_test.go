package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func tarGz(t *testing.T, name, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	w := tar.NewWriter(gz)
	for _, f := range [][2]string{{"README.md", "readme"}, {name, content}} {
		require.NoError(t, w.WriteHeader(&tar.Header{Name: f[0], Mode: 0o755, Size: int64(len(f[1]))}))
		_, err := w.Write([]byte(f[1]))
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	require.NoError(t, gz.Close())
	return buf.Bytes()
}

func zipped(t *testing.T, name, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	f, err := w.Create(name)
	require.NoError(t, err)
	_, err = f.Write([]byte(content))
	require.NoError(t, err)
	require.NoError(t, w.Close())
	return buf.Bytes()
}

func releases(t *testing.T, latest string, files map[string][]byte) string {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/latest", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, latest, http.StatusFound)
	})
	for name, content := range files {
		mux.HandleFunc("/download/v1.3.0/"+name, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(content)
		})
	}
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server.URL
}

func checksum(name string, content []byte) []byte {
	return fmt.Appendf(nil, "%x  %s\n", sha256.Sum256(content), name)
}

func TestLatest(t *testing.T) {
	version, err := Source{URL: releases(t, "/tag/v1.3.0", nil)}.Latest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "1.3.0", version)

	_, err = Source{URL: releases(t, "/releases", nil)}.Latest(context.Background())
	assert.ErrorContains(t, err, "no version")
}

func TestDownload(t *testing.T) {
	linux, windows := "pgbranch_1.3.0_linux_amd64.tar.gz", "pgbranch_1.3.0_windows_arm64.zip"
	files := map[string][]byte{
		linux:   tarGz(t, "pgbranch", "linux binary"),
		windows: zipped(t, "pgbranch.exe", "windows binary"),
	}
	files["checksums.txt"] = append(checksum(linux, files[linux]), checksum(windows, files[windows])...)
	url := releases(t, "/tag/v1.3.0", files)

	binary, err := Source{URL: url, GOOS: "linux", GOARCH: "amd64"}.Download(context.Background(), "1.3.0")
	require.NoError(t, err)
	assert.Equal(t, "linux binary", string(binary))

	binary, err = Source{URL: url, GOOS: "windows", GOARCH: "arm64"}.Download(context.Background(), "1.3.0")
	require.NoError(t, err)
	assert.Equal(t, "windows binary", string(binary))

	_, err = Source{URL: url, GOOS: "freebsd", GOARCH: "amd64"}.Download(context.Background(), "1.3.0")
	assert.ErrorContains(t, err, "no build for freebsd/amd64")

	_, err = Source{URL: url, GOOS: "linux", GOARCH: "amd64"}.Download(context.Background(), "9.9.9")
	assert.ErrorContains(t, err, "404")
}

func TestDownloadRejectsWrongChecksum(t *testing.T) {
	name := "pgbranch_1.3.0_linux_amd64.tar.gz"
	url := releases(t, "/tag/v1.3.0", map[string][]byte{
		name:            tarGz(t, "pgbranch", "tampered"),
		"checksums.txt": checksum(name, []byte("original")),
	})
	_, err := Source{URL: url, GOOS: "linux", GOARCH: "amd64"}.Download(context.Background(), "1.3.0")
	assert.ErrorContains(t, err, "checksum")
}

func TestReplace(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "pgbranch")
	require.NoError(t, os.WriteFile(target, []byte("one"), 0o755))

	for _, content := range []string{"two", "three"} {
		require.NoError(t, Replace(target, []byte(content)))
		got, err := os.ReadFile(target)
		require.NoError(t, err)
		assert.Equal(t, content, string(got))
	}

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	if runtime.GOOS == "windows" {
		assert.Len(t, entries, 2)
		return
	}
	assert.Len(t, entries, 1)
	info, err := os.Stat(target)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o755), info.Mode().Perm())
}
