---
title: Getting started
nav_order: 2
description: Install pgbranch and create your first database branches
---

# Getting started

## Installation

Download a binary for Linux, macOS or Windows from the
[releases page](https://github.com/ateleris/pgbranch/releases/latest), or use Go:

```bash
go install github.com/ateleris/pgbranch/cmd/pgbranch@latest
```

A container image is published to `ghcr.io/ateleris/pgbranch` for each release.

### Updating

```bash
pgbranch self-update           # install the latest release
pgbranch self-update --check   # only show whether there is one
```

This downloads the release from GitHub, verifies its checksum and replaces the
binary you ran. Versions before 1.3.0 do not have this command, so update those
by installing pgbranch again.

{: .note }
> `pgbranch update` is something else: it saves the working database to a
> branch's snapshot.

### Requirements

- A reachable PostgreSQL server – branching and checkout run entirely
  in-process over the wire protocol (via `pgx`), no `psql`/`createdb`/`dropdb`
  needed.
- `pg_dump` and `pg_restore` on `PATH`, version-compatible with the server,
  if any database uses (or resolves to, under `auto`) the `dump` clone
  strategy, or for `push`/`pull`.
- `git`, if you use `pgbranch hook install` / `pgbranch sync`.
- Go 1.26+, only for `go install` or building from source

## Set up a project

Run `init` inside your git repository, with the name of your development
database:

```bash
pgbranch init -d myapp_dev --hook
```

This connects to `localhost:5432` as `postgres` unless you pass `-H`, `-p` and
`-U`. Put the password in `PGPASSWORD` or `~/.pgpass`; see
[Passwords](configuration.md#passwords).

`init` saves the current state of the database as the baseline branch, `main` by
default. Use `--baseline develop` if your main branch has another name. If git is
on a different branch, that branch gets a snapshot too.

The configuration goes into `.pgbranch/`, which is excluded from git
automatically.

## Work with branches

With the hook installed, `git checkout` and `git switch` are all you need. The
first time you switch to a git branch, its database branch is created from the
baseline.

You can also do it by hand:

```bash
pgbranch checkout -b experiment       # create a branch from the current state
pgbranch checkout main                # switch back
pgbranch branch                       # list branches and their size
pgbranch status                       # show where you are
```

Switching saves the branch you leave, so changes to the data are kept. To throw
them away and start again from the baseline:

```bash
pgbranch reset
```

## Next steps

- [Git workflow](git-workflow.md): what the hook does, and when it does nothing
- [Managing branches](branches.md): disk space, pruning and protection
- [Commands](commands.md): the full list
