---
title: Home
nav_order: 1
description: Snapshot, switch and restore PostgreSQL databases like git branches
---

# pgbranch
{: .no_toc }

Git branching for your PostgreSQL database.
{: .fs-6 .fw-300 }

[Get started](getting-started.md){: .btn .btn-primary .mr-2 }
[View on GitHub](https://github.com/ateleris/pgbranch){: .btn }

You run migrations on a feature branch, then switch back to `main`. The code
is back to normal, but the database still has the feature's schema, and nothing
works until you roll it back by hand or re-seed.

pgbranch gives every git branch its own copy of the database and switches them
together:

```bash
pgbranch init -d myapp_dev --hook   # snapshot the database, install the git hook

git checkout -b feature-x           # the database gets a feature-x branch too
# ... run migrations, change data ...

git checkout main                   # code and database are both back on main
```

## Features

| Feature | What it does |
| --- | --- |
| [Follows git](git-workflow.md) | A post-checkout hook switches the database whenever you switch branches. |
| [Several databases](databases.md) | One branch can cover all the databases your app uses, and they switch together. |
| [TimescaleDB](databases.md#clone-strategies) | Hypertables are cloned with `pg_dump` and `pg_restore` where a template copy does not work. |
| [Production dumps](restore.md) | Turn a `pg_dump` file into a branch and switch to it when you need it. |
| [Schema diff and merge](schema.md) | See what a branch changed, or generate the migration for it. |
| [Remotes](remotes.md) | Share snapshots with your team through S3, R2, GCS or a shared folder. |

## How it works

PostgreSQL can create a database as a file-level copy of another one, called a
template. pgbranch uses this to keep one snapshot database per branch. Checking
out a branch saves the working database to the current branch's snapshot, then
replaces it with a copy of the target branch's snapshot. Your connection string
never changes.

![On git checkout feature-x, pgbranch saves myapp_dev to the main snapshot and loads the feature-x snapshot into it](assets/checkout.svg)

{: .warning }
> pgbranch is for **local development only**. A checkout replaces your working
> database and closes all connections to it.

pgbranch is [MIT licensed](https://github.com/ateleris/pgbranch/blob/main/LICENSE)
and started as a fork of [le-vlad/pgbranch](https://github.com/le-vlad/pgbranch).
