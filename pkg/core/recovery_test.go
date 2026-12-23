package core

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ateleris/pgbranch/internal/testutil"
	"github.com/ateleris/pgbranch/pkg/postgres"
	"github.com/ateleris/pgbranch/pkg/storage"
)

func TestSnapshotBookkeeping(t *testing.T) {
	it := testutil.SetupIntegrationTest(t)
	defer it.Cleanup()
	ctx := it.Ctx
	cfg := it.GetConfig()

	require.NoError(t, execSQL(ctx, cfg, "CREATE TABLE items (id INT); INSERT INTO items VALUES (1), (2)"))
	require.NoError(t, Initialize(it.TestDir.Path, cfg))
	b, err := Open(it.TestDir.Path)
	require.NoError(t, err)

	exists := func(t *testing.T, db string) bool {
		t.Helper()
		ok, err := b.Client.Exists(ctx, db)
		require.NoError(t, err)
		return ok
	}

	t.Run("branch names that sanitize alike get their own snapshots", func(t *testing.T) {
		require.NoError(t, b.CreateBranch(ctx, "fix/login", ""))
		require.NoError(t, b.CreateBranch(ctx, "fix-login", ""))
		first := b.Metadata.Branches["fix/login"].Snapshot
		second := b.Metadata.Branches["fix-login"].Snapshot
		assert.NotEqual(t, first, second)
		assert.True(t, exists(t, first))
		assert.True(t, exists(t, second))
	})

	t.Run("sizes are recorded on create and update", func(t *testing.T) {
		require.NoError(t, b.CreateBranch(ctx, "sized", ""))
		branch := b.Metadata.Branches["sized"]
		size, ok := branch.Size()
		require.True(t, ok)
		assert.Positive(t, size)

		branch.Sizes = nil
		sizes, err := b.MeasureSizes(ctx)
		require.NoError(t, err)
		assert.Len(t, sizes, 1, "only unknown sizes are measured")
		require.NoError(t, b.SetSizes(sizes))
		_, ok = branch.Size()
		assert.True(t, ok)

		branch.Sizes = nil
		require.NoError(t, b.UpdateBranch(ctx, "sized"))
		_, ok = branch.Size()
		assert.True(t, ok)
	})

	t.Run("a failed delete keeps the branch so it can be retried", func(t *testing.T) {
		require.NoError(t, b.CreateBranch(ctx, "stuck", ""))
		snap := b.Metadata.Branches["stuck"].Snapshot
		require.NoError(t, execSQL(ctx, cfg, "ALTER DATABASE "+snap+" IS_TEMPLATE true"))

		require.Error(t, b.DeleteBranch(ctx, "stuck", false))
		saved, err := storage.LoadMetadata(it.TestDir.Path)
		require.NoError(t, err)
		require.True(t, saved.BranchExists("stuck"))
		assert.Equal(t, snap, saved.Branches["stuck"].Snapshot)

		require.NoError(t, execSQL(ctx, cfg, "ALTER DATABASE "+snap+" IS_TEMPLATE false"))
		require.NoError(t, b.DeleteBranch(ctx, "stuck", false))
		assert.False(t, exists(t, snap))
	})

	t.Run("orphans are found, everything else is left out", func(t *testing.T) {
		orphans, err := b.OrphanDatabases(ctx)
		require.NoError(t, err)
		assert.Empty(t, orphans)

		orphan := storage.SnapshotDBName(cfg.Database, "killed")
		scratch := postgres.ScratchDBName(cfg.Database)
		orphanScratch := postgres.ScratchDBName(orphan)
		for _, db := range []string{orphan, scratch, orphanScratch, "other_pgbranch_main", postgres.ScratchDBName("other")} {
			require.NoError(t, b.Client.CreateEmptyDatabase(ctx, db))
		}

		orphans, err = b.OrphanDatabases(ctx)
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{orphan, scratch, orphanScratch}, orphans)

		err = b.CreateBranch(ctx, "killed", "")
		assert.ErrorIs(t, err, postgres.ErrDatabaseExists)
	})

	t.Run("a branch restored from a dump is protected", func(t *testing.T) {
		if _, err := exec.LookPath("pg_dump"); err != nil {
			t.Skip("pg_dump not available")
		}
		dump := filepath.Join(t.TempDir(), "dump.pgc")
		cmd := exec.Command("pg_dump", "-Fc", "-h", cfg.Host, "-p", strconv.Itoa(cfg.Port), "-U", cfg.User, "-f", dump, cfg.Database)
		cmd.Env = append(os.Environ(), "PGPASSWORD="+cfg.Password)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)

		require.NoError(t, b.CreateBranchFromDump(ctx, "prod-copy", "", DumpSource{Database: cfg.Database, Path: dump}))
		branch := b.Metadata.Branches["prod-copy"]
		assert.True(t, branch.Protected)

		require.NoError(t, b.Checkout(ctx, "prod-copy"))
		count, err := countRows(ctx, cfg, "items")
		require.NoError(t, err)
		assert.Equal(t, 2, count)

		assert.Error(t, b.CreateBranchFromDump(ctx, "nope", "", DumpSource{Database: "unknown", Path: dump}))
	})

	t.Run("a cancelled checkout leaves the working database in place", func(t *testing.T) {
		current := b.CurrentBranch()
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		require.Error(t, b.Checkout(cancelled, "sized"))
		assert.Equal(t, current, b.CurrentBranch())
		assert.True(t, exists(t, cfg.Database))
	})
}
