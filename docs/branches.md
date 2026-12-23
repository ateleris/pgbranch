---
title: Managing branches
nav_order: 4
description: Disk space, pruning, protected branches and orphan databases
---

# Managing branches

## Disk Space

Every snapshot is a full copy of the database, so branches add up.
`pgbranch branch` shows what each one uses:

```
* feature-auth    360.2 MB
  main            344.0 MB
  prod-copy         3.1 GB  protected

Total: 3.8 GB in 3 branch(es)
```

Sizes are recorded when a snapshot is written, so listing is instant and works
without a connection. Branches from before sizes were recorded show `?` until
you run `pgbranch branch --size` once, which can take a while on a server with
many snapshots.

## Pruning

```bash
pgbranch prune                 # pick from branches not checked out for 7+ days
pgbranch prune -d 30           # use a different threshold
pgbranch prune --gone          # branches whose git branch no longer exists locally
pgbranch prune --gone --dry-run  # only show what would be deleted
```

The baseline branch, the current branch and protected branches are never pruned.

## Protected Branches

```bash
pgbranch protect prod-copy
pgbranch unprotect prod-copy
```

`prune` skips a protected branch, and `delete` refuses to delete it without
`--force`. Use it for branches that have no git branch of their own, which
`prune --gone` would otherwise consider gone. Branches created with
[`pgbranch restore`](restore.md) are protected automatically.

## Orphan Databases

If pgbranch is killed halfway through an operation, a database can be left on
the server that belongs to no branch. `pgbranch orphans` lists them, and
`pgbranch orphans --drop` drops them after asking for confirmation.

Only names pgbranch would generate for this workspace's databases are
considered. Another workspace that manages a database of the *same name* on the
same server (such as a second clone of your repository) generates the same
names, so its snapshots are listed too: check before dropping.

## Snapshot databases

When you run `pgbranch branch feature-x` on a database called `myapp_dev`, it creates a new database called `myapp_dev_pgbranch_feature_x`. That's your snapshot.

Your working database stays as `myapp_dev`. When you checkout, it gets replaced with a copy of the snapshot.

Snapshot names are built as `<database>_pgbranch_<branch>`, where the branch
name is lowercased, every character outside `[a-z0-9_]` becomes `_`, and runs
of `_` are collapsed to one. If the result would exceed 63 bytes (Postgres's
identifier limit), it's truncated so the last 7 bytes are `_` followed by
the first 6 hex characters of the SHA-1 hash of the original (unsanitized)
branch name. The same suffix is added when another branch already uses the
name, e.g. for `fix-login` when `fix/login` exists. This only affects newly created branches; existing snapshots keep
whatever name is already recorded in their metadata.
