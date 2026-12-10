# Worktrees and hook managers

## Where the hook goes

maiao asks Git where the `commit-msg` hook belongs, so `core.hooksPath` and
worktrees are respected:

```bash
git rev-parse --git-path hooks/commit-msg
```

On each `git review`:

- **No hook there:** with `maiao.autoInstallHook` true it is installed; otherwise
  you are asked, and answering no ends the run without a review.
- **maiao's hook, an older version:** at a terminal you are offered an update.
  Any hook mentioning `Change-Id` counts as maiao's, so answering yes to this
  question replaces a customised Gerrit hook.
- **Another tool's hook:** see below.

## When another tool owns the commit-msg hook

Git runs one `commit-msg` hook, and husky, lefthook and pre-commit want that
place too. maiao does not overwrite theirs. It writes its own beside it as
`maiao-commit-msg` and offers to add one line to the existing one:

```console
$ git review install
.husky/commit-msg was installed by something else. Add a line to it that also runs maiao's hook? [y/N] y
Installed the commit message hook at .husky/maiao-commit-msg, and added a call to it to .husky/commit-msg
```

The line goes right after the shebang, so it runs even if the hook ends with
`exit 0` or `exec`:

```sh
"$(dirname -- "$0")/maiao-commit-msg" "$1" || exit 1
```

If you decline, nothing changes and the line is printed for you. A hook that is
not a shell script is never edited. Without a terminal, maiao installs its hook
beside yours, prints the line and exits with status 4.

`git review install --force` **replaces** the other hook instead.

If your hook manager regenerates its file, run `git review install` again to put
the line back.

## Worktrees

Linked worktrees share the main repository's hooks and config, so there is nothing
extra to install. The exception is a **relative** `core.hooksPath`, which Git
resolves inside each worktree: install the hook in each one.

You can review from several worktrees. Different commits have different
`Change-Id`s, so they get different branches and pull requests.

## From outside the repository

```bash
git review -C ~/src/project
```
