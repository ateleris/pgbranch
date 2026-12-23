package postgres

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// RestoreDumpFile creates dst empty and restores the pg_dump archive at path
// into it (custom, tar or directory format -- anything pg_restore accepts).
// jobs > 1 passes -j to pg_restore, which only the custom and directory
// formats support. If the archive contains the timescaledb extension, dst
// goes through timescaledb_pre_restore/timescaledb_post_restore around the
// restore, like the dump clone strategy, with the extension at the version
// recorded in the dump. On failure dst is dropped.
func (c *Client) RestoreDumpFile(ctx context.Context, dst, path string, jobs int) (err error) {
	defer func(start time.Time) { c.logOp("restore dump file", start, err, "file", path, "to", dst) }(time.Now())

	if err := checkDumpToolsAvailable(); err != nil {
		return err
	}
	if err := checkIdentifierLen(dst); err != nil {
		return err
	}
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("dump file: %w", err)
	}

	hasTimescale, err := dumpHasExtension(ctx, path, "timescaledb")
	if err != nil {
		return err
	}

	if err := c.CreateEmptyDatabase(ctx, dst); err != nil {
		return fmt.Errorf("failed to create destination database: %w", err)
	}

	if err := c.restoreDumpFileInto(ctx, dst, path, jobs, hasTimescale); err != nil {
		c.DiscardDatabase(ctx, dst)
		return err
	}
	return nil
}

func (c *Client) restoreDumpFileInto(ctx context.Context, dst, path string, jobs int, hasTimescale bool) error {
	if hasTimescale {
		if err := c.createTimescaleForDump(ctx, dst, path); err != nil {
			return err
		}
		if err := c.execOnDB(ctx, dst, "SELECT timescaledb_pre_restore()"); err != nil {
			return fmt.Errorf("failed to run timescaledb_pre_restore: %w", err)
		}
	}

	args := c.buildRestoreArgs(dst)
	if jobs > 1 {
		args = append(args, "-j", fmt.Sprintf("%d", jobs))
	}
	args = append(args, path)

	var restoreErr error
	stderr, err := c.runRestore(ctx, args, c.buildEnv(), nil)
	if err != nil && isCriticalRestoreError(stderr) {
		restoreErr = fmt.Errorf("pg_restore failed: %w\nstderr: %s", err, stderr)
	}

	if hasTimescale {
		if postErr := c.execOnDB(context.WithoutCancel(ctx), dst, "SELECT timescaledb_post_restore()"); postErr != nil && restoreErr == nil {
			restoreErr = fmt.Errorf("failed to run timescaledb_post_restore: %w", postErr)
		}
	}
	if restoreErr != nil {
		return restoreErr
	}

	count, err := c.TableCount(ctx, dst)
	if err != nil {
		return fmt.Errorf("failed to count restored tables: %w", err)
	}
	if count == 0 {
		return fmt.Errorf("restore verification failed: no tables restored from %s", path)
	}
	return nil
}

// dumpHasExtension reports whether the archive's table of contents contains
// a CREATE EXTENSION entry for ext.
func dumpHasExtension(ctx context.Context, path, ext string) (bool, error) {
	out, err := readDump(ctx, "-l", path)
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, ";") {
			continue
		}
		if strings.Contains(line, " EXTENSION - "+ext+" ") || strings.HasSuffix(line, " EXTENSION - "+ext) {
			return true, nil
		}
	}
	return false, nil
}

// createTimescaleForDump creates the timescaledb extension in dst at the
// version the dump was made with, since its data only fits that version's
// catalog. Dumps from timescaledb versions that do not record it get the
// server's default version.
func (c *Client) createTimescaleForDump(ctx context.Context, dst, path string) error {
	version, err := dumpTimescaleVersion(ctx, path)
	if err != nil {
		return err
	}

	// Databases created from a template1 that already has the extension
	// inherit it, possibly at another version.
	if err := c.execOnDB(ctx, dst, "DROP EXTENSION IF EXISTS timescaledb CASCADE"); err != nil {
		return fmt.Errorf("failed to replace timescaledb extension: %w", err)
	}

	createSQL := "CREATE EXTENSION timescaledb"
	if version != "" {
		available, err := c.extensionVersionAvailable(ctx, dst, "timescaledb", version)
		if err != nil {
			return err
		}
		if !available {
			return fmt.Errorf(
				"dump was made with timescaledb %s, which this server does not provide; install that version "+
					"on the server, or run `ALTER EXTENSION timescaledb UPDATE` on the source and dump it again",
				version,
			)
		}
		createSQL += " VERSION " + quoteLiteral(version)
	}
	if err := c.execOnDB(ctx, dst, createSQL); err != nil {
		return fmt.Errorf("failed to create timescaledb extension: %w", err)
	}
	return nil
}

func (c *Client) extensionVersionAvailable(ctx context.Context, db, ext, version string) (bool, error) {
	conn, err := c.connect(ctx, db)
	if err != nil {
		return false, fmt.Errorf("failed to check available %s versions: %w", ext, err)
	}
	defer func() { _ = conn.Close(ctx) }()

	var available bool
	err = conn.QueryRow(ctx,
		"SELECT EXISTS(SELECT 1 FROM pg_available_extension_versions WHERE name = $1 AND version = $2)",
		ext, version,
	).Scan(&available)
	if err != nil {
		return false, fmt.Errorf("failed to check available %s versions: %w", ext, err)
	}
	return available, nil
}

// dumpTimescaleVersion returns the timescaledb version recorded in the dump's
// copy of the timescaledb metadata table, or "" if there is none.
func dumpTimescaleVersion(ctx context.Context, path string) (string, error) {
	out, err := readDump(ctx, "--data-only", "-n", "_timescaledb_catalog", "-t", "metadata", "-f", "-", path)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(out), "\n") {
		if fields := strings.Split(line, "\t"); len(fields) > 1 && fields[0] == "timescaledb_version" {
			return fields[1], nil
		}
	}
	return "", nil
}

func readDump(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "pg_restore", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if strings.Contains(msg, "text format dump") {
			return nil, fmt.Errorf("this is a plain SQL dump, which pg_restore cannot read; create it with `pg_dump -Fc` instead")
		}
		return nil, fmt.Errorf("failed to read dump file: %w: %s", err, msg)
	}
	return out, nil
}
