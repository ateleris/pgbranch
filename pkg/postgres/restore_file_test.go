package postgres

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ateleris/pgbranch/internal/testutil"
	"github.com/ateleris/pgbranch/pkg/config"
)

func dumpToFile(t *testing.T, cfg *config.Config, db, format string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dump")
	cmd := exec.Command("pg_dump", "-F", format, "-h", cfg.Host, "-p", strconv.Itoa(cfg.Port), "-U", cfg.User, "-f", path, db)
	cmd.Env = append(os.Environ(), "PGPASSWORD="+cfg.Password)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", out)
	return path
}

func TestRestoreDumpFile(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}
	if err := checkDumpToolsAvailable(); err != nil {
		t.Skip(err)
	}

	ctx := context.Background()
	pg, err := testutil.StartPostgresContainer(ctx)
	require.NoError(t, err)
	defer func() { _ = pg.Stop(ctx) }()
	cfg := pg.GetConfig()
	client := NewClient(cfg)

	mustExecSQL(t, ctx, cfg, cfg.Database, `
		CREATE TABLE widgets AS SELECT g AS id, md5(g::text) AS name FROM generate_series(1, 400000) g;
		CREATE INDEX ON widgets (name);
	`)
	custom := dumpToFile(t, cfg, cfg.Database, "c")

	assertGone := func(t *testing.T, db string) {
		t.Helper()
		exists, err := client.Exists(ctx, db)
		require.NoError(t, err)
		assert.False(t, exists, "%s must not be left behind", db)
	}

	t.Run("custom format in parallel", func(t *testing.T) {
		require.NoError(t, client.RestoreDumpFile(ctx, "from_custom", custom, 4))
		assert.Equal(t, 400000, mustCountRows(t, ctx, cfg, "from_custom", "widgets"))
	})

	t.Run("tar format", func(t *testing.T) {
		require.NoError(t, client.RestoreDumpFile(ctx, "from_tar", dumpToFile(t, cfg, cfg.Database, "t"), 1))
		assert.Equal(t, 400000, mustCountRows(t, ctx, cfg, "from_tar", "widgets"))
	})

	t.Run("plain SQL is rejected with a reason", func(t *testing.T) {
		err := client.RestoreDumpFile(ctx, "from_plain", dumpToFile(t, cfg, cfg.Database, "p"), 1)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "plain SQL dump")
		assertGone(t, "from_plain")
	})

	t.Run("a broken file reports pg_restore's message", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "broken")
		require.NoError(t, os.WriteFile(path, []byte("not a dump"), 0o600))
		err := client.RestoreDumpFile(ctx, "from_broken", path, 1)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "archive")
	})

	t.Run("an existing database is left alone", func(t *testing.T) {
		err := client.RestoreDumpFile(ctx, "from_custom", custom, 1)
		require.ErrorIs(t, err, ErrDatabaseExists)
		assert.Equal(t, 400000, mustCountRows(t, ctx, cfg, "from_custom", "widgets"))
	})

	t.Run("an interrupted restore cleans up", func(t *testing.T) {
		interrupted, cancel := context.WithCancel(ctx)
		go func() {
			for {
				if ok, err := client.Exists(ctx, "from_interrupted"); ok || err != nil {
					break
				}
			}
			cancel()
		}()
		require.Error(t, client.RestoreDumpFile(interrupted, "from_interrupted", custom, 1))
		assertGone(t, "from_interrupted")
	})

	t.Run("an interrupted template clone cleans up", func(t *testing.T) {
		for _, delay := range []time.Duration{0, 20 * time.Millisecond, 60 * time.Millisecond, 120 * time.Millisecond} {
			interrupted, cancel := context.WithTimeout(ctx, delay)
			err := client.CloneDatabase(interrupted, cfg.Database, "clone_interrupted", StrategyTemplate)
			cancel()
			if err == nil {
				require.NoError(t, client.DropDatabaseByName(ctx, "clone_interrupted"))
				continue
			}
			time.Sleep(300 * time.Millisecond)
			assertGone(t, "clone_interrupted")
		}
	})

	t.Run("a commit is not interrupted halfway", func(t *testing.T) {
		require.NoError(t, client.CreateEmptyDatabase(ctx, "commit_target"))
		p, err := client.PrepareReplace(ctx, cfg.Database, "commit_target", StrategyTemplate)
		require.NoError(t, err)

		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		require.NoError(t, p.Commit(cancelled))
		assert.Equal(t, 400000, mustCountRows(t, ctx, cfg, "commit_target", "widgets"))
	})
}

func TestRestoreDumpFile_TimescaleVersion(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}
	if err := checkDumpToolsAvailable(); err != nil {
		t.Skip(err)
	}
	ctx := context.Background()
	cfg := timescaleConfig(t, ctx)
	client := NewClient(cfg)

	conn, err := pgx.Connect(ctx, cfg.ConnectionURLForDB("postgres"))
	require.NoError(t, err)
	var older string
	err = conn.QueryRow(ctx, `
		SELECT v.version FROM pg_available_extension_versions v
		JOIN pg_available_extensions e ON e.name = v.name AND e.default_version <> v.version
		WHERE v.name = 'timescaledb' AND v.version ~ '^\d+\.\d+\.\d+$'
		ORDER BY string_to_array(v.version, '.')::int[] DESC LIMIT 1`).Scan(&older)
	require.NoError(t, err)
	require.NoError(t, conn.Close(ctx))

	require.NoError(t, client.CreateEmptyDatabase(ctx, "ts_src"))
	mustExecSQL(t, ctx, cfg, "ts_src", "DROP EXTENSION IF EXISTS timescaledb CASCADE")
	mustExecSQL(t, ctx, cfg, "ts_src", "CREATE EXTENSION timescaledb VERSION '"+older+"'")
	mustExecSQL(t, ctx, cfg, "ts_src", `
		CREATE TABLE metrics (time TIMESTAMPTZ NOT NULL, value DOUBLE PRECISION);
		SELECT create_hypertable('metrics', 'time');
		INSERT INTO metrics SELECT now() - (i || ' minutes')::interval, i FROM generate_series(1, 50) i;
	`)
	dump := dumpToFile(t, cfg, "ts_src", "c")

	recorded, err := dumpTimescaleVersion(ctx, dump)
	require.NoError(t, err)
	assert.Equal(t, older, recorded)

	require.NoError(t, client.RestoreDumpFile(ctx, "ts_dst", dump, 1))
	assert.Equal(t, 50, mustCountRows(t, ctx, cfg, "ts_dst", "metrics"))
	version, err := client.ExtensionVersion(ctx, "ts_dst", "timescaledb")
	require.NoError(t, err)
	assert.Equal(t, older, version)

	available, err := client.extensionVersionAvailable(ctx, "ts_dst", "timescaledb", "0.0.1")
	require.NoError(t, err)
	assert.False(t, available)
}
