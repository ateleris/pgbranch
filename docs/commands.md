---
title: Commands
nav_order: 11
description: Every pgbranch command and its flags
---

# Commands

Run `pgbranch <command> --help` for details and examples. Commands find the
workspace by walking up from the current directory, so they work anywhere in the
repository.

## Branches

| Command | What it does |
| --- | --- |
| `pgbranch branch` | List branches and their size. `--size` measures sizes that are not known yet. |
| `pgbranch branch <name>` | Create a branch from the working state. `--from <branch>` copies another branch instead. |
| `pgbranch checkout <name>` | Save the current branch and switch. `-b` creates the branch first, optionally `--from` another one. |
| `pgbranch update [name]` | Save the working state to a branch without switching. |
| `pgbranch reset` | Replace the working state with the baseline's snapshot. `--from <branch>` uses another one, `-y` skips the prompt. |
| `pgbranch delete <name>` | Delete a branch. `--force` also deletes the current or a protected one. |
| `pgbranch restore <name> <file>` | Create a branch from a `pg_dump` file. See [Restoring a dump](restore.md). |
| `pgbranch status` | Show the current branch, the databases and the log file location. |
| `pgbranch log` | List branches with creation time and parent. |

## Housekeeping

| Command | What it does |
| --- | --- |
| `pgbranch prune` | Choose from branches not checked out for a week. `-d <days>` changes the threshold, `-y` prunes all of them. |
| `pgbranch prune --gone` | Prune branches whose git branch no longer exists locally. |
| `pgbranch prune --dry-run` | Only show what would be pruned. Works with `--gone`. |
| `pgbranch protect <name>...` | Keep branches from being pruned or deleted. |
| `pgbranch unprotect <name>...` | Remove the protection. |
| `pgbranch orphans` | Find leftover databases. `--drop` drops them, `-y` skips the prompt. |

## Git

| Command | What it does |
| --- | --- |
| `pgbranch hook install` | Install the post-checkout hook. |
| `pgbranch hook uninstall` | Remove it. |
| `pgbranch sync` | Switch to the database branch of the current git branch, creating it if needed. |

## Schema

These use the primary database only, the first one passed to `init`.

| Command | What it does |
| --- | --- |
| `pgbranch diff <a> [b]` | Compare two branches, or a branch with the working database. `--stat` and `--sql` change the output. |
| `pgbranch merge <source> <target>` | Apply schema changes to another branch (beta). `--dry-run` or `--migration-file` leave it untouched. |

## Remotes

These use the primary database only.

| Command | What it does |
| --- | --- |
| `pgbranch remote add <name> <url>` | Add a remote. `--no-credentials` skips the prompts. |
| `pgbranch remote list` | List remotes. |
| `pgbranch remote remove <name>` | Remove a remote. |
| `pgbranch remote set-default <name>` | Choose the default remote. |
| `pgbranch remote ls-remote` | List the branches on a remote. |
| `pgbranch remote delete <branch>` | Delete a branch from a remote. |
| `pgbranch push <branch>` | Upload a branch. `--force` overwrites, `-d` adds a description, `-r` picks the remote. |
| `pgbranch pull <branch>` | Download a branch. `--as` renames it, `--force` overwrites the local one, `-r` picks the remote. |
| `pgbranch keys status` | Show where the key that encrypts remote credentials is. |
| `pgbranch keys generate` | Create that key. `--force` replaces it, which makes saved credentials unreadable. |

## Setup

| Command | What it does |
| --- | --- |
| `pgbranch init -d <database>` | Set up a workspace. See the options below. |
| `pgbranch migrate -c <file>` | Copy a database to another server. See [Continuous migration](migrate.md). |
| `pgbranch completion <shell>` | Print a completion script for bash, zsh, fish or PowerShell. |
| `pgbranch version` | Print the version. |
| `pgbranch self-update` | Update pgbranch itself to the latest release. `--check` only shows whether there is one. |

### Init options

```
-d, --database stringArray   Database name (repeatable); optionally 'name:strategy' (auto|template|dump)
    --strategy string        Default clone strategy for databases without one (auto|template|dump)
-H, --host string            PostgreSQL host (default "localhost")
-p, --port int               PostgreSQL port (default 5432)
-U, --user string            PostgreSQL user (default "postgres")
-W, --password string        PostgreSQL password (stored in plain text; prefer PGPASSWORD or ~/.pgpass)
    --baseline string        Baseline branch name (default "main")
    --hook                   Install the post-checkout git hook
```
