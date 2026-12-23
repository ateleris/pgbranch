package cli

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ateleris/pgbranch/internal/lock"
	"github.com/ateleris/pgbranch/internal/testutil"
	"github.com/ateleris/pgbranch/pkg/config"
	"github.com/ateleris/pgbranch/pkg/storage"
)

func TestStateAcrossProcesses(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	ctx := context.Background()
	pg, err := testutil.StartPostgresContainer(ctx)
	require.NoError(t, err)
	defer func() { _ = pg.Stop(ctx) }()

	bin := filepath.Join(buildPgbranch(t), "pgbranch")
	dir := t.TempDir()
	env := append(os.Environ(), "PGPASSWORD="+pg.Password, "HOME="+t.TempDir())

	command := func(args ...string) *exec.Cmd {
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		cmd.Env = env
		return cmd
	}
	run := func(t *testing.T, args ...string) string {
		t.Helper()
		out, err := command(args...).CombinedOutput()
		require.NoError(t, err, "pgbranch %v: %s", args, out)
		return string(out)
	}
	metadata := func(t *testing.T) *storage.Metadata {
		t.Helper()
		meta, err := storage.LoadMetadata(dir)
		require.NoError(t, err)
		return meta
	}
	// answer runs a command up to its prompt, calls before, then answers yes.
	answer := func(t *testing.T, before func(), args ...string) (string, error) {
		t.Helper()
		cmd := command(args...)
		stdin, err := cmd.StdinPipe()
		require.NoError(t, err)
		stdout, err := cmd.StdoutPipe()
		require.NoError(t, err)
		cmd.Stderr = cmd.Stdout
		require.NoError(t, cmd.Start())

		reader := bufio.NewReader(stdout)
		output := ""
		for !strings.Contains(output, "[y/N]") {
			c, err := reader.ReadByte()
			require.NoError(t, err, "no prompt: %s", output)
			output += string(c)
		}
		before()
		_, err = io.WriteString(stdin, "y\n")
		require.NoError(t, err)
		rest, err := io.ReadAll(reader)
		require.NoError(t, err)
		return output + string(rest), cmd.Wait()
	}

	run(t, "init", "-d", pg.Database, "-H", pg.Host, "-p", strconv.Itoa(pg.Port), "-U", pg.User)

	t.Run("reset notices a checkout made while it was waiting", func(t *testing.T) {
		out, err := answer(t, func() { run(t, "checkout", "-b", "feature") }, "reset")
		require.Error(t, err)
		assert.Contains(t, out, "nothing was reset")

		meta := metadata(t)
		assert.True(t, meta.BranchExists("feature"))
		assert.Equal(t, "feature", meta.CurrentBranch)
	})

	t.Run("prune keeps a branch protected while it was waiting", func(t *testing.T) {
		run(t, "branch", "old")
		meta := metadata(t)
		meta.Branches["old"].CreatedAt = meta.Branches["old"].CreatedAt.AddDate(0, 0, -30)
		require.NoError(t, meta.Save())

		out := run(t, "prune", "-y", "--dry-run")
		assert.Contains(t, out, "nothing was deleted")
		require.True(t, metadata(t).BranchExists("old"))

		cmd := exec.Command("git", "init", "-q", dir)
		require.NoError(t, cmd.Run())
		out, err := answer(t, func() { run(t, "protect", "old") }, "prune", "--gone")
		require.NoError(t, err)
		assert.Contains(t, out, "protected")
		assert.True(t, metadata(t).BranchExists("old"))
	})

	t.Run("mutating commands respect the lock", func(t *testing.T) {
		l, err := lock.Acquire(config.RootDir(dir))
		require.NoError(t, err)
		defer func() { _ = l.Release() }()

		for _, args := range [][]string{{"update"}, {"branch", "x"}, {"protect", "old"}, {"checkout", "old"}, {"orphans"}} {
			out, err := command(args...).CombinedOutput()
			require.Error(t, err, "%v", args)
			assert.Contains(t, string(out), "already in progress", "%v", args)
		}
	})

	t.Run("branch list shows sizes and protection", func(t *testing.T) {
		out := run(t, "branch")
		assert.Regexp(t, `\* feature\s+[\d.]+ MB`, out)
		assert.Regexp(t, `old\s+[\d.]+ MB\s+protected`, out)
		assert.Contains(t, out, "Total:")

		meta := metadata(t)
		meta.Branches["old"].Sizes = nil
		require.NoError(t, meta.Save())
		assert.Contains(t, run(t, "branch"), "Size unknown for 1 branch(es)")
		assert.NotContains(t, run(t, "branch", "--size"), "Size unknown")
		assert.NotContains(t, run(t, "branch"), "Size unknown", "measured sizes are saved")
	})

	t.Run("orphans are dropped on request only", func(t *testing.T) {
		assert.Contains(t, run(t, "orphans"), "No orphan databases")

		meta := metadata(t)
		orphan := meta.Branches["old"].Snapshot
		require.NoError(t, meta.DeleteBranch("old"))
		require.NoError(t, meta.Save())

		out, err := command("branch", "old").CombinedOutput()
		require.Error(t, err)
		assert.Contains(t, string(out), "pgbranch orphans")

		assert.Contains(t, run(t, "orphans"), orphan)
		assert.Contains(t, run(t, "orphans", "--drop", "-y"), "Dropped "+orphan)
		assert.Contains(t, run(t, "orphans"), "No orphan databases")
	})

	t.Run("pull replaces a branch without losing its protection", func(t *testing.T) {
		if _, err := exec.LookPath("pg_dump"); err != nil {
			t.Skip("pg_dump not available")
		}
		run(t, "remote", "add", "origin", t.TempDir())
		run(t, "push", "feature")

		out, err := command("pull", "feature").CombinedOutput()
		require.Error(t, err)
		assert.Contains(t, string(out), "--force")

		run(t, "pull", "feature", "--as", "copy")
		run(t, "protect", "copy")
		run(t, "pull", "feature", "--as", "copy", "--force")
		branch := metadata(t).Branches["copy"]
		require.NotNil(t, branch)
		assert.True(t, branch.Protected)
		_, ok := branch.Size()
		assert.True(t, ok)
		run(t, "checkout", "copy")

		meta := metadata(t)
		delete(meta.Branches, "copy")
		meta.CurrentBranch = "feature"
		require.NoError(t, meta.Save())
		out, err = command("pull", "feature", "--as", "copy").CombinedOutput()
		require.Error(t, err)
		assert.Contains(t, string(out), "pgbranch orphans")
		run(t, "orphans", "--drop", "-y")
	})

	t.Run("operations end up in the log file", func(t *testing.T) {
		data, err := os.ReadFile(logPath(dir))
		require.NoError(t, err)
		log := string(data)
		assert.Contains(t, log, `cmd="pgbranch checkout feature --branch=true"`)
		assert.Contains(t, log, `msg="clone database"`)
		assert.Contains(t, log, "nothing was reset")
		assert.NotContains(t, log, pg.Password+"@")
	})
}
