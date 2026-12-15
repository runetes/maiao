# Quick start

You will create a stack of two pull requests, change the first one after review,
and merge it. You need [maiao installed](installation.md) and a repository you
can push to, ideally a scratch one.

The output below comes from a test repository on a Gitea forge. Your URLs, hashes
and IDs will differ.

## 1. Set up once

```bash
git review install --global
gh auth login --hostname github.com
```

For another forge, see [Providers and authentication](providers.md). The first
command is explained in
[Getting started](getting-started.md#1-install-the-commit-msg-hook).

## 2. Make two commits

In a clone of your repository:

```bash
git review install
git switch -c add-users

echo "CREATE TABLE users (id int);" > schema.sql
git add schema.sql
git commit -m "Add users table"

echo "package main // handler" > users.go
git add users.go
git commit -m "Add users endpoint"
```

The hook added an ID to each message:

```console
$ git log -2 --format='%h %s%n%n%b'
5d49c7e Add users endpoint

Change-Id: I39906cf5286e69f72427d33473165e7b93265eb4

c23a0ab Add users table

Change-Id: If0db7acb0d0c090f5556b841734fde5281e4d592
```

If you see no `Change-Id:` line, stop and check
[the hook](troubleshooting.md#commits-have-no-change-id).

## 3. Create the pull requests

```console
$ git review
created PR https://gitea.example.com/me/demo/pulls/1
created PR https://gitea.example.com/me/demo/pulls/2
```

Open them. Pull request 1 contains one commit and targets `main`. Pull request 2
is titled `[need #1] Add users endpoint` and targets
`maiao.If0db7acb0d0c090f5556b841734fde5281e4d592`, the branch of the first, so
its diff shows only the second commit.

## 4. Change the first one

A reviewer wants a primary key. Make the edit, and commit it as a fix to the
first commit (`HEAD~1` here; any SHA in the stack works):

```bash
echo "CREATE TABLE users (id int primary key);" > schema.sql
git add schema.sql
git commit --fixup HEAD~1
```

Then run `git review` again:

```console
$ git review
Rebasing (2/4)Rebasing (3/4)Rebasing (4/4)Executing: /usr/local/bin/git-review
updated PR https://gitea.example.com/me/demo/pulls/1
updated PR https://gitea.example.com/me/demo/pulls/2
Successfully rebased and updated refs/heads/add-users.

$ git log --oneline origin/main..
f91e0f9 Add users endpoint
e7cb463 fixup! Add users table
c23a0ab Add users table
```

maiao moved the `fixup!` commit under the second change and pushed both. The
fixup stays a separate commit in pull request 1, so the reviewer can see what
changed. [Squash it](updating-changes.md#squash-the-fixups) if you prefer one
commit.

## 5. Merge the first one

Merge pull request 1 on your forge. Keep the `Change-Id:` line in the commit
message that lands on `main`: that is how maiao knows it merged
([details](merging.md#keep-the-change-id-on-the-target-branch)). Then:

```console
$ git review
Rebasing (1/2)Rebasing (2/2)Executing: /usr/local/bin/git-review
updated PR https://gitea.example.com/me/demo/pulls/2
Successfully rebased and updated refs/heads/add-users.

$ git log --oneline origin/main..
7981a28 Add users endpoint
```

Your branch now holds only the unmerged commit, on top of the new `main`, and
pull request 2 targets `main`.

## Next

- [Answer review comments](updating-changes.md)
- [Reorder, insert, split or drop changes](restructuring.md)
- [Concepts](concepts.md), to see why this works
