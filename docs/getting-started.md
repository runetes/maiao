# Getting started

The shortest path from an installed `git-review` to a first review. For a
walk-through with output, see the [quick start](quick-start.md).

## 1. Install the commit-msg hook

maiao identifies each change by a `Change-Id:` line that a Git hook adds to your
commit messages. Install the hook once for every repository:

```bash
git review install --global
```

This sets two keys in your global Git config:

| Key | Effect |
|---|---|
| `init.templateDir` | Git copies the hook into repositories you create or clone from now on |
| `maiao.autoInstallHook` | `git review` installs the hook, without asking, in repositories that already exist |

If you already have an `init.templateDir`, the hook is added to it. Your hooks
directory is not redirected, so other hooks keep working.

For one repository only, run `git review install` inside it.

A repository you cloned earlier gets the hook on its first `git review`. Commits
made before that have no `Change-Id`; maiao adds one by rebasing them. To have it
from your first commit, also run `git review install` there.

## 2. Provide a token

For GitHub, sign in with `gh auth login --hostname github.com`. Alternatively,
export the variable for your forge:

```bash
export GITHUB_TOKEN=...    # GITLAB_TOKEN, GITEA_TOKEN, FORGEJO_TOKEN, ...
```

or use `~/.netrc`:

```
machine git.example.com
  login your-username
  password your-token
```

GitHub.com needs a second `netrc` entry. Scopes, Bitbucket, password managers and
SSH are in [Providers and authentication](providers.md).

## 3. Name a self-hosted forge

Skip this for `github.com`, `gitlab.com`, `codeberg.org`, `bitbucket.org` and
`origin.cursor.com`.

```bash
git config --global maiao.provider gitea   # github, gitlab, gitea, forgejo, bitbucket, origin
```

If you do not, maiao asks the first time and saves the answer in the repository.

## 4. Commit and review

```bash
git switch -c my-feature
git commit -am "First change"
git commit -am "Second change"
git log -2 --format=%B        # each message ends with a Change-Id: line
git review
```

The branch is optional: commits made directly on `main` are reviewed too.

## Hooks from other tools

husky, lefthook and pre-commit install their own `commit-msg` hook where maiao's
goes. maiao does not overwrite it. See
[Worktrees and hook managers](hooks-and-worktrees.md#when-another-tool-owns-the-commit-msg-hook).

## Scripts, CI and agents

Batch mode, exit statuses and the `--json` schema are in
[Automation](automation.md).

## Next

- [Answer review comments](updating-changes.md)
- [Merge the stack](merging.md)
- [Concepts](concepts.md)
