---
title: Continuous migration
nav_order: 9
description: Copy a database to another server with logical replication
---

# Continuous migration

Continuously migrate a PostgreSQL database to another instance using logical replication. Copies schema, performs an initial data snapshot, then streams live changes – all with table-by-table progress.

```bash
# Full migration (schema + snapshot + live streaming)
pgbranch migrate -c migration.yaml

# Copy schema only
pgbranch migrate -c migration.yaml --schema-only

# Copy schema + initial data, then stop (no live streaming)
pgbranch migrate -c migration.yaml --snapshot-only

# Keep replication slot on exit for later resume
pgbranch migrate -c migration.yaml --keep
```

## Configuration

Create a YAML file describing the source and target:

```yaml
source:
  host: source-db.example.com
  port: 5432
  database: myapp
  user: replicator
  password: secret
  sslmode: require          # disable, allow, prefer (default), require, verify-ca, verify-full

target:
  host: target-db.example.com
  port: 5432
  database: myapp
  user: admin
  password: secret
  sslmode: require

# Tables to migrate (use ["*"] for all user tables)
tables:
  - public.users
  - public.orders
  - public.products

# Optional settings
slot_name: migrate_slot            # replication slot name (default: migrate_slot)
publication_name: migrate_pub      # publication name (default: migrate_pub)
batch_size: 10000                  # rows per batch during snapshot (default: 10000)
```

## How It Works

1. **Validate** – Checks source has `wal_level=logical`, verifies connectivity, resolves table list
2. **Schema Copy** – Extracts DDL from source (tables, columns, indexes, constraints, enums, functions) and applies to target
3. **Setup Replication** – Creates a publication and replication slot on source, exports a consistent snapshot
4. **Initial Snapshot** – Copies all table data using PostgreSQL's COPY protocol at the consistent snapshot point
5. **WAL Streaming** – Streams INSERT/UPDATE/DELETE changes in real-time via logical decoding (pgoutput)
6. **Shutdown** – On Ctrl+C: flushes checkpoint, drops slot + publication (unless `--keep` is set)

## Requirements

- Source PostgreSQL must have `wal_level=logical` (set with `ALTER SYSTEM SET wal_level = 'logical'` + restart)
- Source user must have `REPLICATION` privilege
- Tables should have a `PRIMARY KEY` for UPDATE/DELETE replication
- At least one free replication slot on source

## Resume Support

If interrupted, a checkpoint file is saved alongside your config. Re-running the same command skips completed tables and resumes WAL streaming from the last confirmed position. Use `--keep` to preserve the replication slot across runs.

## Progress Display

Shows a rich TUI with per-table progress bars during the snapshot phase and live counters (inserts, updates, deletes, ops/sec) during streaming. Falls back to periodic log lines in non-TTY environments.
