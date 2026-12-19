# Troubleshooting

`-v 4` prints debug logs and goes with any command:

```bash
git review -v 4
```

## Commits have no Change-Id

Find the hook Git runs and look at it:

```bash
cat "$(git rev-parse --git-path hooks/commit-msg)"
ls -l "$(git rev-parse --git-path hooks/commit-msg)"
```

- Missing or not executable: `git review install`.
- It mentions neither `Change-Id` nor `maiao-commit-msg`: it belongs to
  [another tool](hooks-and-worktrees.md#when-another-tool-owns-the-commit-msg-hook).
- It is right but still adds nothing: check `git config gerrit.createChangeId`.
  It must not be `false`.
- The commit was made with `--no-verify`, or its subject starts with `word! `.

You do not need to repair existing commits: `git review` rebases them and adds the
IDs.

## The rebase succeeds but no pull request is created

You see `Successfully rebased and updated ...` with no `created PR` or
`updated PR` lines, and exit status 0. You have a custom sequence editor, which
takes precedence over the one maiao uses to give Git its list of steps.

```bash
git config --show-origin --get sequence.editor
echo "$GIT_SEQUENCE_EDITOR"
```

Remove whichever is set (`git config --global --unset sequence.editor`,
`unset GIT_SEQUENCE_EDITOR`) and run `git review` again.

## The rebase did not complete

Exit status 3. Nothing was pushed by this run.

**Conflict:** `git status` shows a rebase in progress.

```bash
# resolve the files
git add <files>
git rebase --continue     # creates and updates the pull requests
```

Or give up with `git rebase --abort`.

**`cannot rebase: You have unstaged changes`:** no rebase was started, whatever
the message suggests. Commit or stash, then run `git review` again, or set
`rebase.autoStash`.

## A merged change was not detected

The rebase stops with `The previous cherry-pick is now empty`, or an old pull
request keeps being updated. The commit on the target branch lost the
[`Change-Id` line](merging.md#keep-the-change-id-on-the-target-branch). If you are
sure that change is merged:

```bash
git rebase --skip
```

maiao then finishes the review for the remaining commits. If the squash changed
the content, you get a conflict instead of an empty commit; `git rebase --skip`
is still the answer for a merged commit.

## squash! or amend! commits

maiao does not support them. The hook gives them no `Change-Id`, and the run
fails partway with `already a rebase-merge directory`.

```bash
git rebase --abort
git -c sequence.editor=true rebase -i --autosquash origin/main
git review
```

## unmatched fixups

A `fixup!` commit's subject matches no commit below it in the stack. Its target
was reworded, or has already merged. In `git rebase -i`, move the line under the
right commit and change it to `fixup`, or change it to `reword` and give it a
subject of its own.

## A fixup disappeared

You added a fixup to a change that had already merged; maiao dropped both. Right
after that run, the old tip is in `ORIG_HEAD`; later, find it with `git reflog`.

```bash
git log --oneline ORIG_HEAD -5    # find the fixup! commit
git cherry-pick <sha>
git commit --amend                # give it a normal subject; the hook adds an ID
git review
```

## A second pull request for the same change

The commit's `Change-Id` changed, usually through `git commit --amend -m`. Put the
old line back, in the last paragraph of the message, and close the extra pull
request yourself:

```bash
git commit --amend      # or "reword" in git rebase -i
git review
```

The old ID is the part after `maiao.` in the first pull request's source branch.

## unable to find token, or authorization failed

Exit status 2.

- For GitHub, check `gh auth status --hostname github.com` (or use your Enterprise
  hostname). An exported `GITHUB_TOKEN` takes precedence over the CLI login.
- If you use `.netrc`, check the machine name. GitHub.com API calls look up
  [`api.github.com`](providers.md#github-and-github-enterprise).
- The message lists what each source answered; `exit status 128` is
  `git credential fill` finding nothing.
- `authorization failed` means the token was refused: check its scopes and expiry.

## cannot tell which provider the host is

Set [`maiao.provider`](providers.md#which-forge-is-this), and check its spelling.

## SSH host key mismatch

The server presented a different key from the one on record: it was rekeyed, or
something is intercepting the connection. maiao cannot tell which. Verify the new
key through a channel you trust, then remove the old one:

```bash
ssh-keygen -R git.example.com -f ~/.ssh/known_hosts
```

Pass `-f`: `ssh-keygen` ignores `$HOME`, so without it you may edit a different
file from the one maiao reads.

## SSH authentication fails where git works

Your `~/.ssh/config` probably has an option maiao cannot read. See
[SSH remotes](providers.md#ssh-remotes).

## `git review` waits after pushing

Over SSH and HTTP(S), Maiao waits for your forge to end the push, as `git push` does. A
forge accepts the branches first and then records them, and hanging up in between could
leave a branch that its web interface and API do not know about.

If the server has not ended the push after 5 minutes, Maiao stops waiting, prints a
warning and carries on: the branches are pushed. It prints a warning too when the
server reports the push successful and then ends it with an error. In both cases, check
that the forge shows the branches and that the pull requests point at your latest
commits. Over SSH, run `git review -v 4` to see what the server printed.

## A pull request that stopped updating (Gitea, Forgejo)

A forge can receive a push and never process it: the pull request stays on an old
commit, shows its branch as deleted, or `git review` fails with
`409 pull request already exists`. maiao up to 1.8.1 caused this over SSH;
**upgrade, then run `git review` again** from the same commits. maiao notices
and pushes the branch again, keeping the pull request and its conversation. It says so:

```
<url> was not updated by the forge after the push, pushing it again
```

Checks on the pull request may start twice when this happens.

## Other messages

| Message | Cause and fix |
|---|---|
| `nothing to review` | No commits beyond the target branch, or all of them already merged. Not an error |
| `merge commits are not supported in the review workflow` | Replace the merge: `git rebase origin/main` |
| `multiple URLs not supported` | Leave one URL on the remote |
| `remote not found` | There is no `origin`: pass `--remote` |
| `reference not found` | The target branch does not exist on the remote. Check the name, or pass the right one |
| `funny refname` with `-R` | A commit has no `Change-Id`; run without `-R` |
| `invalid repository path` / `expecting <org>/<repo>` | The remote URL is not `owner/repo` |
| `could not be reopened` / `closed as merged by the provider` | A new pull request is opened; the old conversation stays at the URL shown |
| `a pull request could not be moved off the base branch about to be overwritten` | Nothing was pushed. On GitHub, a native stack still owns it, for instance because a pull request in it is queued for merge. Dequeue or unstack, then retry |
| `... left targeting main: run git review again` | A run failed after moving pull requests aside; run it again |
| `repository does not exist` | You are not in a Git repository; check `-C` |
