---
title: Configuration
nav_order: 10
description: Settings, passwords and the log file
---

# Configuration

## Config file

`.pgbranch/config.json`, written by `init` and updated by the CLI as you add
remotes or change settings:

```json
{
  "databases": [
    { "name": "app", "strategy": "auto" },
    { "name": "app_identity", "strategy": "dump" }
  ],
  "host": "localhost",
  "port": 5432,
  "user": "postgres",
  "baseline_branch": "main",
  "new_branch_from": "baseline",
  "follow_worktrees": false
}
```

| Field | Default | Meaning |
| --- | --- | --- |
| `databases` | – | List of `{name, strategy}`. `strategy` is `""`/`auto`, `template` or `dump`. |
| `database` | – | Legacy single-database field; still read, migrated in memory to `databases` on load. |
| `host`, `port`, `user`, `password` | `localhost`, `5432`, `postgres`, `""` | Connection settings. |
| `baseline_branch` | `main` | The branch new branches clone from by default, and the one `prune --gone` never removes. |
| `new_branch_from` | `baseline` | Where `sync` clones a newly auto-created branch from: `baseline` or `current`. |
| `follow_worktrees` | `false` | Whether the git hook also runs inside linked worktrees. |
| `remotes`, `default_remote` | – | Configured remote storage backends (see [Remotes](remotes.md)). |

Configs from before multiple databases (with only a top-level `database`
field) keep working unchanged – they're normalized to `databases` in memory
every time they're loaded, and rewritten in the new format the next time
pgbranch saves the config.

## Passwords

`init` no longer requires `-W`. pgbranch's own connections (via `pgx`) and
the `pg_dump`/`pg_restore` it shells out to for the `dump` strategy and for
`push`/`pull` all honor the standard libpq mechanisms, so prefer one of:

- the `PGPASSWORD` environment variable
- a `~/.pgpass` entry

If you do pass `-W`, `init` stores the password in `.pgbranch/config.json`
**in plain text** and prints a warning telling you so.

## Log file

Every command that changes something is recorded in `.pgbranch/pgbranch.log`,
along with each database it cloned, restored, dropped or renamed, how long that
took, and any error. This includes syncs started by the git hook, whose output is
easy to miss in an editor or GUI git client.

```
time=2026-12-23T13:50:05.584+01:00 level=INFO msg=start pid=6934 cmd="pgbranch branch fix/login" version=v1.2.0
time=2026-12-23T13:50:05.634+01:00 level=INFO msg="clone database" pid=6934 from=app to=app_pgbranch_fix_login strategy=auto duration=50ms
time=2026-12-23T13:50:05.640+01:00 level=INFO msg=done pid=6934 cmd="pgbranch branch fix/login" duration=56ms
```

`pgbranch status` prints the file's location. At 5 MB it is moved to
`pgbranch.log.1`, replacing the previous one. Passwords are not logged.
