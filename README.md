# maiao

![Go workflow status](https://github.com/runetes/maiao/actions/workflows/go.yml/badge.svg)
![License](https://img.shields.io/github/license/runetes/maiao)

`git review` opens one pull request (merge request on GitLab) per commit on your
branch, and stacks each one on the one below it.

It is for people who want small reviews without managing a branch per change. A
reviewer can follow a 50-line commit; a pull request holding eight commits gets
skimmed. Splitting it by hand means one branch per step, each rebased and
retargeted whenever an earlier one changes or merges. With maiao you keep a
plain series of commits on one local branch, and the pull requests are derived
from it. This is Gerrit's model of review, applied to ordinary forges.

> maiao is a community fork of
> [adevinta/maiao](https://github.com/adevinta/maiao), which is no longer
> actively maintained. Development continues here.

## What you get

```console
$ git switch -c add-users
$ git commit -m "Add users table"
$ git commit -m "Add users endpoint"
$ git review
created PR https://gitea.example.com/me/demo/pulls/1
created PR https://gitea.example.com/me/demo/pulls/2
```

| Pull request | Title | Target branch |
|---|---|---|
| 1 | `Add users table` | `main` |
| 2 | `[need #1] Add users endpoint` | the review branch of pull request 1 |

Each description holds the commit message body, followed by collapsible lists of
the changes below and above it in the stack.

When a reviewer asks for something on the first change, you commit the fix with
`git commit --fixup` and run `git review` again. Both pull requests are updated.
When the first one merges, the next `git review` drops its commit from your
branch and retargets the second one to `main`.

## Providers

| Forge | Recognised host | Drafts | Native stacks |
|---|---|---|---|
| GitHub, GitHub Enterprise | `github.com` | yes | registered when the instance supports them |
| GitLab | `gitlab.com` | yes, `Draft:` title | no |
| Gitea | none, configure it | yes, `WIP:` title | no |
| Forgejo, Codeberg | `codeberg.org` | yes, `WIP:` title | no |
| Bitbucket Cloud | `bitbucket.org` | no | no |
| Cursor Origin (beta) | `origin.cursor.com` | yes | parent link set when a pull request is created |

For a self-hosted forge, tell maiao which one it is:
`git config --global maiao.provider gitea`. Details and tokens are in
[Providers and authentication](docs/providers.md).

## Install

With Homebrew (macOS and Linux, builds from source):

```bash
brew tap runetes/maiao https://github.com/runetes/maiao.git
brew install maiao
```

Or take a binary from the
[releases page](https://github.com/runetes/maiao/releases) and put it on your
`PATH` under the name `git-review`; the name is what makes `git review` work.
Windows, building from source and shell completion are covered in
[Installation](docs/installation.md).

## Quick start

For a repository on GitHub that you already cloned:

```bash
git review install --global          # add the commit-msg hook everywhere
gh auth login --hostname github.com  # or set GITHUB_TOKEN with the repo scope

git switch -c my-feature
git commit -am "First change"
git commit -am "Second change"
git review                           # two stacked pull requests
```

To change an earlier commit after review:

```bash
git add <files>
git commit --fixup <sha-of-that-commit>
git review
```

The [quick start](docs/quick-start.md) walks through the same steps with their
output, up to the first merge.

## Know before you start

- maiao **rebases your local branch** when the target has moved, a commit has no
  `Change-Id`, or a `fixup!` commit needs to move. Commit or stash first.
- maiao force-pushes branches named `maiao.<Change-Id>`. Do not commit on them.
- maiao never closes a pull request or deletes a branch. If you drop a commit,
  close its pull request yourself.
- Titles and descriptions are rewritten from your commit messages on every run.
- History must be linear: no merge commits in the stack.
- `sequence.editor` or `GIT_SEQUENCE_EDITOR` makes maiao's rebase finish without
  submitting anything. See
  [Troubleshooting](docs/troubleshooting.md#the-rebase-succeeds-but-no-pull-request-is-created).

## Documentation

- [Documentation index](docs/README.md), with a reading path per goal
- [Quick start](docs/quick-start.md)
- [Concepts](docs/concepts.md)
- [Updating a stack](docs/updating-changes.md) and [merging it](docs/merging.md)
- [CI, scripts and coding agents](docs/automation.md)
- [Reference](docs/reference.md)
- [Troubleshooting](docs/troubleshooting.md)

The project site is <https://maiao.runetes.dev/>, built from [`site/`](site/)
and published by [`.github/workflows/pages.yml`](.github/workflows/pages.yml) on
a push to `main`.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Report bugs in the
[issue tracker](https://github.com/runetes/maiao/issues).

## Licence

MIT, see [LICENSE](LICENSE). The software is provided "as is", without
warranties; see [DISCLAIMER.md](DISCLAIMER.md).
