# Concepts

## Why one pull request per commit

![A tweet: "10 lines of code = 10 issues. 500 lines of code = looks fine. Code reviews."](img/code_reviews_tweet.jpeg)

Small changes get read. The usual way to get them is a branch per step, which you
then have to rebase and retarget by hand. A stack gives you the small reviews and
leaves you one branch to work on.

## A commit is a change

Each commit between the target branch and your `HEAD` is one change, and each
change has one pull request. The order of your commits is the order of the stack.
So shape commits the way you want them reviewed: one logical change each, each
building and passing its tests on its own, in dependency order.

## The Change-Id

The `commit-msg` hook that maiao installs (Gerrit's hook, embedded in the binary)
adds a line to each message:

```
Add users table

Creates the table the endpoint reads.

Change-Id: If0db7acb0d0c090f5556b841734fde5281e4d592
```

A commit's SHA changes every time you rewrite it. The `Change-Id` does not, so it
is what ties a commit to its pull request.

| You do | The Change-Id |
|---|---|
| `git commit --amend --no-edit`, rebase, cherry-pick | stays |
| `git commit --amend` and keep the line in the editor | stays |
| `git commit --amend -m ...` or `-F ...` | **replaced**: you get a second pull request |
| delete or edit the line | the same |

Keep the line in the last paragraph of the message, with the other trailers
(`Signed-off-by`, `Co-Authored-By`). The hook only looks there, and adds a second
ID if it is anywhere else.

## Review branches

Each change is force-pushed to `maiao.<Change-Id>`. Those branches belong to
maiao: anything you commit or push on them is overwritten by the next
`git review`.

Your local branch has whatever name you like, or is `main` itself.

## The stack

The bottom pull request targets the target branch. Each one above targets the
review branch of the one below:

```
main
 └─ maiao.I1111  pull request 1: "Add users table"
     └─ maiao.I2222  pull request 2: "[need #1] Add users endpoint"
         └─ maiao.I3333  pull request 3: "[need #2] Add admin page"
```

On every run maiao rewrites each title and description from the commit message:

- the title is the commit subject, prefixed `[need #N]` when it sits on another
  pull request;
- the description is the commit body, then your local branch name, then the
  changes below and above in the stack.

Edits you make to a title or description in the web interface are lost on the
next run. Body lines shaped like `Word: text` (`Note: careful here`, `Fixes: #12`)
are treated as trailers and left out of the description.

## Fixups

`git commit --fixup <sha>` creates a commit titled `fixup! <subject of that commit>`.
maiao matches it to its target **by that title**, moves it directly after the
target, and counts it as part of the same change. It is not squashed.

## What the rebase does

Before pushing, `git review` fetches the remote. It rebases your local branch if:

- the target branch has commits you do not have,
- a commit has no `Change-Id`, or
- commits are out of order, which is the case for a `fixup!` placed above another
  change.

When the target has moved, the rebase also drops commits whose `Change-Id` is
already on it. If none of these applies, your branch is not touched.

## Merged changes

maiao does not ask the forge whether a pull request merged. It looks for the
`Change-Id` in the new commits on the target branch. See
[Merge a stack](merging.md).

## Closed and reordered pull requests

If you close a pull request but keep its commit, the next run reopens it, except
on Bitbucket, which cannot reopen, so a new one is created. A pull request the
forge considers merged cannot be reopened anywhere; maiao creates a new one and
tells you where the old conversation is.

maiao never closes a pull request, deletes a branch or merges anything.

## Native stacks

Stacking by target branch works on every forge. Some also record the stack as an
object of its own:

- **GitHub:** with two or more changes, maiao registers a native stack if the
  instance has the stacks API. The answer to that probe is cached for 24 hours.
  New pull requests are added to an existing stack. When you reorder changes,
  maiao dissolves the stack first, because GitHub will not retarget pull requests
  it owns, and registers it again. Control this with
  [`maiao.useNativeStack`](reference.md#git-configuration).
- **Cursor Origin:** a new pull request is given its parent's number.
- **Others:** maiao does nothing beyond setting target branches.
