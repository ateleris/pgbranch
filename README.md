<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-dark.svg">
    <img src="docs/assets/logo.svg" alt="pgbranch" width="420">
  </picture>
</p>

<p align="center">Git branching for your PostgreSQL database.</p>

<p align="center">
  <a href="https://github.com/ateleris/pgbranch/actions/workflows/ci.yml"><img src="https://github.com/ateleris/pgbranch/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
  <a href="https://github.com/ateleris/pgbranch/releases/latest"><img src="https://img.shields.io/github/v/release/ateleris/pgbranch" alt="Latest release"></a>
</p>

<p align="center"><b><a href="https://ateleris.github.io/pgbranch/">Documentation</a></b></p>

Run migrations on a feature branch, switch back to `main`, and your database no
longer matches your code. pgbranch gives every git branch its own copy of the
database and switches them together.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/checkout-dark.svg">
  <img src="docs/assets/checkout.svg" alt="On git checkout feature-x, pgbranch saves myapp_dev to the main snapshot and loads the feature-x snapshot into it">
</picture>

## Install

Download a binary for Linux, macOS or Windows from the
[latest release](https://github.com/ateleris/pgbranch/releases/latest), or use Go:

```bash
go install github.com/ateleris/pgbranch/cmd/pgbranch@latest
```

## Quick start

```bash
cd my-project
pgbranch init -d myapp_dev --hook   # snapshot the database, install the git hook

git checkout -b feature-x           # the database gets a feature-x branch too
# ... run migrations, change data ...

git checkout main                   # code and database are both back on main
```

pgbranch connects to `localhost:5432` as `postgres` by default. Set the password
with `PGPASSWORD` or `~/.pgpass`.

> [!WARNING]
> For local development only. A checkout replaces your working database and
> closes all connections to it.

## Commands

| Command | What it does |
| --- | --- |
| `pgbranch branch` | List branches and their size |
| `pgbranch checkout <name>` | Switch branches, `-b` creates one |
| `pgbranch reset` | Discard changes and go back to the baseline |
| `pgbranch restore <name> <file>` | Create a branch from a `pg_dump` file |
| `pgbranch prune --gone` | Delete branches whose git branch is gone |
| `pgbranch protect <name>` | Keep a branch from being pruned or deleted |
| `pgbranch diff <a> [b]` | Compare the schema of two branches |

There is more, such as several databases per project, TimescaleDB, remotes and a
Go library. See the [full command list](https://ateleris.github.io/pgbranch/commands.html)
and the [documentation](https://ateleris.github.io/pgbranch/).

## Development

```bash
go test -short ./...   # unit tests
go test ./...          # everything, needs Docker and pg_dump
```

## License

[MIT](LICENSE). Started as a fork of
[le-vlad/pgbranch](https://github.com/le-vlad/pgbranch).
