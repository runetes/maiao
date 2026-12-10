# Merge a stack

maiao does not merge. You merge on your forge, bottom first, and run
`git review` between merges.

## One at a time, from the bottom

1. Merge the bottom pull request, the one that targets your target branch.
2. Run `git review`. It drops the merged commit, rebases the rest and retargets
   the next pull request.
3. Check that the next one now targets the target branch, then merge it.

Do not merge an upper pull request while it still targets a `maiao.*` branch: its
commits would go into that branch, not into `main`.

## Keep the Change-Id on the target branch

maiao recognises a merged change by finding its `Change-Id:` line in the commit
messages that arrived on the target branch.

| Merge method | Detected |
|---|---|
| Merge commit, rebase or fast-forward | yes |
| Squash, with a message that includes the `Change-Id:` line | yes |
| Squash, with a message built from the title or description only | **no** |

The pull request description does not contain the `Change-Id`. If your forge can
use it as the squash message, choose the setting that uses commit messages
instead.

When detection fails, the rebase usually stops on a commit that has become empty.
See [Troubleshooting](troubleshooting.md#a-merged-change-was-not-detected).

## When everything has merged

`git review` prints `nothing to review` and leaves your branch where it was.
Update it yourself:

```bash
git pull --rebase
```

or switch to `main`, pull, and delete the branch.

## Review branches left on the remote

maiao does not delete `maiao.*` branches. Enable your forge's option to delete
the source branch on merge, or delete them yourself.
