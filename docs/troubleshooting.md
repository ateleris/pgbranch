---
title: Troubleshooting
nav_order: 12
description: Common problems and how to solve them
---

# Troubleshooting

## Something went wrong and you missed the message

Look at the end of
`.pgbranch/pgbranch.log`. See [Log File](configuration.md#log-file).

## The database didn't switch with the git branch

The log shows whether the
hook ran and why it failed. If there is no `pgbranch sync --hook` entry for the
checkout, check that the hook is installed (`pgbranch hook install`), that
`pgbranch version` finds the version you expect on `PATH`, and that the checkout
wasn't one of the cases [sync skips](git-workflow.md#when-sync-does-nothing).

## Database already exists when creating a branch

Usually left over from an
operation that was killed. See [Orphan Databases](branches.md#orphan-databases).

## Database is being accessed by other users

Normal transient noise
from the `template` clone strategy (typically a TimescaleDB background
worker reconnecting right after its connection was terminated). pgbranch
retries automatically up to 5 times with a short backoff. If it still fails
after that, something is reconnecting persistently – e.g. a connection
pooler, or an app process that wasn't actually stopped – stop it and try
again.

## The hook doesn't run in a worktree

Linked worktrees are skipped by
`sync` (and therefore the hook) by default, since they typically share one
working database that switches from other worktrees would fight over. Set
`"follow_worktrees": true` in `.pgbranch/config.json` if you want the hook
to run there anyway.

## `pg_dump`/`pg_restore` version mismatch

The `dump` clone strategy (and
`push`/`pull`) shells out to `pg_dump`/`pg_restore`, which must be on `PATH`
and should not be older than the server's version; an older client can fail
to dump newer server features. Install matching (or newer) PostgreSQL client
tools if you see version-related dump/restore errors.

## Limitations

- This is for **local development only**. Don't use this in production.
- Checkout **replaces your working database(s)** and terminates active
  connections. The current state is saved to the current branch's snapshot
  first; if no branch is checked out yet, it is lost.
- Checkout is a safe swap: the target snapshot is cloned into a temporary
  database first, and only swapped into place once that clone succeeds. If
  cloning fails, your working database is left untouched and the temporary
  database is dropped.
- Snapshots are full database copies. They take disk space.
- `push`, `pull`, `diff` and `merge` only operate on the primary (first
  configured) database; the rest are ignored by those commands.
