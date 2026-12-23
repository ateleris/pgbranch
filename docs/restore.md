---
title: Restoring a dump
nav_order: 6
description: Create a branch from a pg_dump file
---

# Restoring a dump

`pgbranch restore <branch> <dump-file>` creates a new branch from an
existing `pg_dump` archive (custom, tar or directory format), e.g. a copy of
production:

```bash
pgbranch restore prod-copy dump.tar -d myapp --checkout
```

The dump is restored straight into the new branch's snapshot for one
database (`-d`, required when more than one is configured). The other
databases are cloned from the working databases, or from another branch with
`--from <branch>`. `-j <n>` runs `pg_restore` in parallel (custom and
directory formats only). Plain SQL dumps are not supported.

The new branch is [protected](branches.md#protected-branches), so `prune` leaves it alone.
If the restore fails or you press Ctrl-C, nothing is left behind.

Dumps that contain the `timescaledb` extension get
`timescaledb_pre_restore()`/`timescaledb_post_restore()` around the restore, and
the extension is created at the version recorded in the dump. If the server does
not provide that version, the restore fails before touching any data. TimescaleDB
versions that do not record it in the dump (such as 2.12 and older) are restored
at the server's default version, which only works if the two are close enough.

## Options

| Flag | Meaning |
| --- | --- |
| `-d`, `--database` | Database the dump belongs to. Required when more than one is configured. |
| `--from <branch>` | Clone the other databases from this branch instead of the working databases. |
| `-j`, `--jobs <n>` | Parallel `pg_restore` jobs, for custom and directory format dumps. |
| `-c`, `--checkout` | Switch to the new branch afterwards. |

## Creating a dump

```bash
pg_dump -Fc -h prod.example.com -U readonly -f prod.pgc myapp
```

{: .note }
> `pg_restore` must not be older than the `pg_dump` that wrote the file.
