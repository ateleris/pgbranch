---
title: Git workflow
nav_order: 3
description: Switch database branches automatically with git
---

# Git workflow

Install the git hook to switch the database whenever you switch git branches:

```bash
pgbranch hook install
```

Now whenever you run `git checkout feature-x` (or `git switch`), pgbranch
runs `pgbranch sync --hook "$@"`, which checks out the matching DB branch,
creating it first if it doesn't exist yet (from the baseline branch by
default, or from the current working state if `new_branch_from: "current"`
is set – see [Configuration](configuration.md)).

## When sync does nothing

`pgbranch sync` (and the hook) is a no-op when:
- HEAD is detached, or the checkout only touched files (not a branch switch)
- a rebase or merge is in progress
- you're in a linked git worktree, unless `follow_worktrees: true` is set in
  `config.json` (worktrees are skipped by default because they usually share
  one working database, which branch switches in other worktrees would
  otherwise fight over)

You can also run `pgbranch sync` by hand at any time – it reads the current
git branch instead of hook arguments.

## Concurrent operations

Every command that changes branches or databases takes an exclusive lock on
`.pgbranch/lock` while it runs, so two of these commands
(e.g. a hook firing while another one is still in progress) can't race on
the same working databases. In hook mode, if the lock is already held,
sync just prints a message and skips – it never fails your `git
checkout`. Run outside the hook, a held lock is a normal error. A lock file
left behind by a crashed process is detected as stale (the PID it names is
no longer running) and cleared automatically; if that heuristic ever gets
it wrong, delete `.pgbranch/lock` by hand.

The lock is not held while a command waits for you to confirm. If you switch
branches elsewhere before confirming a `reset`, it stops without changing
anything.

Ctrl-C cancels the running operation and removes any half-finished snapshot.
Pressing it a second time quits immediately, without cleaning up.

## Installing the hook

`pgbranch hook install` (also available as `pgbranch init --hook`) writes
its hook to the repository's real hooks directory: `core.hooksPath` if set,
otherwise `<git-common-dir>/hooks`, so it works correctly from any linked
worktree.

- No `post-checkout` hook yet – pgbranch writes a small POSIX `sh` script
  that calls `pgbranch sync --hook "$@"`.
- An existing, foreign `post-checkout` hook – pgbranch appends a guarded
  line instead of overwriting it:
  ```sh
  if command -v pgbranch >/dev/null 2>&1; then pgbranch sync --hook "$@"; fi
  ```
  This never fails the hook (and so never fails `git checkout`) even when
  pgbranch isn't installed, and is idempotent; running install again won't
  duplicate the line. A hook installed by an older version of pgbranch
  (`command -v pgbranch >/dev/null 2>&1 && pgbranch sync --hook "$@"`, whose
  exit status was `command -v pgbranch`'s – 1 when pgbranch wasn't on
  PATH) is recognized and upgraded in place. An old-style hook from a
  previous version of this fork (which called `pgbranch checkout` directly)
  is recognized and replaced.
- `.husky/` or a `lefthook.yml`/`lefthook.yaml` present – pgbranch assumes a
  hook manager owns `post-checkout` and doesn't touch any files. It prints
  the line to add to `.husky/post-checkout`, or the `lefthook.yml` snippet,
  instead.

`pgbranch hook uninstall` removes only what pgbranch itself installed: the
whole file if it's entirely pgbranch's script, or just the guarded line if
it shares the file with a foreign hook.
