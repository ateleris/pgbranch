---
title: Development
nav_order: 14
description: Build pgbranch and run its tests
---

# Development

```bash
go build ./cmd/pgbranch
go test -short ./...     # unit tests
go test ./...            # everything, needs Docker and pg_dump
golangci-lint run ./...
```

The integration tests start PostgreSQL and TimescaleDB containers with
[Testcontainers](https://golang.testcontainers.org/).

## Tests time out under WSL

If every integration test fails after a minute with `dial tcp 172.17.0.1: i/o
timeout`, Testcontainers has mistaken WSL for a container because `/.dockerenv`
exists. Tell it where the containers are reachable:

```bash
export TESTCONTAINERS_HOST_OVERRIDE=localhost
```

## This site

The pages are Markdown files in `docs/`, built by GitHub Pages with
[Just the Docs](https://just-the-docs.com/). Every page has an edit link at the
bottom.
