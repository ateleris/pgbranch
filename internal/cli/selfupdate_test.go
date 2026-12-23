package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ateleris/pgbranch/internal/selfupdate"
)

func TestSelfUpdate(t *testing.T) {
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tw := tar.NewWriter(gz)
	require.NoError(t, tw.WriteHeader(&tar.Header{Name: "pgbranch", Mode: 0o755, Size: 3}))
	_, err := tw.Write([]byte("new"))
	require.NoError(t, err)
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())

	mux := http.NewServeMux()
	mux.HandleFunc("/latest", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/tag/v1.3.0", http.StatusFound)
	})
	mux.HandleFunc("/download/v1.3.0/checksums.txt", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "%x  pgbranch_1.3.0_linux_amd64.tar.gz\n", sha256.Sum256(archive.Bytes()))
	})
	mux.HandleFunc("/download/v1.3.0/pgbranch_1.3.0_linux_amd64.tar.gz", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archive.Bytes())
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	target := filepath.Join(t.TempDir(), "pgbranch")
	info, source, locate := buildInfo, selfUpdateSource, selfUpdateTarget
	defer func() {
		buildInfo, selfUpdateSource, selfUpdateTarget, selfUpdateCheck = info, source, locate, false
	}()
	selfUpdateSource = selfupdate.Source{URL: server.URL, GOOS: "linux", GOARCH: "amd64"}
	selfUpdateTarget = func() (string, error) { return target, nil }

	tests := []struct {
		version string
		check   bool
		output  string
		err     string
		binary  string
	}{
		{version: "1.2.0", check: true, output: "1.3.0 is available", binary: "old"},
		{version: "1.2.0", output: "from 1.2.0 to 1.3.0", binary: "new"},
		{version: "v1.2.0", output: "from 1.2.0 to 1.3.0", binary: "new"},
		{version: "v1.3.0-0.20261223135444-1c358ab0fa52", output: "to 1.3.0", binary: "new"},
		{version: "1.3.0", output: "is the latest release", binary: "old"},
		{version: "v1.3.1-0.20261223135444-1c358ab0fa52+dirty", output: "newer than the latest", binary: "old"},
		{version: "dev", err: "development build", binary: "old"},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s check=%t", tt.version, tt.check), func(t *testing.T) {
			require.NoError(t, os.WriteFile(target, []byte("old"), 0o755))
			buildInfo.Version, selfUpdateCheck = tt.version, tt.check

			var out bytes.Buffer
			selfUpdateCmd.SetOut(&out)
			defer selfUpdateCmd.SetOut(nil)
			selfUpdateCmd.SetContext(context.Background())
			err := runSelfUpdate(selfUpdateCmd, nil)
			if tt.err != "" {
				assert.ErrorContains(t, err, tt.err)
			} else {
				require.NoError(t, err)
				assert.Contains(t, out.String(), tt.output)
			}

			got, err := os.ReadFile(target)
			require.NoError(t, err)
			assert.Equal(t, tt.binary, string(got))
		})
	}
}
