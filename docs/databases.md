---
title: Databases
nav_order: 5
description: Several databases per branch, clone strategies and TimescaleDB
---

# Databases

## Multiple databases

A workspace can manage more than one database, useful when your app is split
across databases (e.g. a main app database and a separate identity/auth
database):

```bash
pgbranch init -d app -d app_identity:dump --baseline main
```

Every branch has its own snapshot of *each* configured database. `branch`,
`checkout`, `delete`, `prune` and `reset` all operate on every database in
the workspace (`status` reports each database's working name, strategy,
snapshot name, existence and size).

`checkout` and `reset` treat all of a branch's databases as one operation:
they first check that a snapshot exists for every configured database
(failing with a clear error naming any that are missing, before touching
anything), then build every database's replacement clone before swapping
any of them into place, so a failure preparing one database's clone never
leaves another already swapped to the new branch. If a swap itself still
fails partway through, the working databases are left inconsistent across
branches; pgbranch clears the current branch in that case so the next save
does not overwrite a snapshot with the mixed state, and the error tells you
to run `pgbranch checkout <branch>` or `pgbranch reset` to recover.

`push`, `pull`, `diff` and `merge` are not multi-database aware: they only
ever act on the primary database, i.e. the first one passed to `-d` (or
config `databases[0]`).

An old config with a single `database` field still loads fine – it's
migrated in memory to a one-entry `databases` list the first time the config
is read.

## Clone strategies

Each database has a clone strategy, set per-database with `-d name:strategy`
or defaulted with `--strategy` (`config.json`'s `strategy` field). Strategies:

- **`auto`** (default) – resolved per clone: `dump` if the source database
  has the `timescaledb` extension installed, `template` otherwise.
- **`template`** – `CREATE DATABASE dst TEMPLATE src`. Fast, file-level
  copy. Connections to `src` are terminated first; if Postgres still reports
  the source "is being accessed by other users" (SQLSTATE `55006`, e.g. a
  TimescaleDB background worker reconnecting right after being terminated),
  it retries up to 5 times with a short backoff.
- **`dump`** – streams `pg_dump -Fc --no-owner --no-privileges` directly
  into `pg_restore --no-owner --no-privileges` (no intermediate file). If the
  source has the `timescaledb` extension, the destination gets
  `CREATE EXTENSION IF NOT EXISTS timescaledb`, then
  `SELECT timescaledb_pre_restore()` before the restore and
  `SELECT timescaledb_post_restore()` after – the post-restore call always
  runs, even if the restore itself failed, so the destination is never left
  with `timescaledb.restoring` stuck on. After restoring, the destination's
  table count (from `information_schema.tables`, excluding the catalog
  schemas) must be at least the source's, or the clone is treated as failed.

`pg_dump` and `pg_restore` must be on `PATH` and version-compatible with
(specifically, not older than) the server for the `dump` strategy to work;
if they're missing, the error names the missing binary with an install hint.
