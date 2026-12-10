# Answer review comments

Change the commit the comment is about; do not add a "fix review remarks" commit.
A new commit is a new pull request.

Start with no unrelated uncommitted edits: when maiao needs to rebase, Git
refuses a dirty tree. `git config --global rebase.autoStash true` stashes and
restores them for you.

## Any commit in the stack

```bash
git log --oneline origin/main..    # find the commit
git add <files>
git commit --fixup <sha>
git review
```

You can add several fixups, to several commits, in any order, then run
`git review` once.

Two cautions:

- A fixup finds its target by commit subject. If you reword a commit that has
  pending fixups, you get `unmatched fixups`. Give commits distinct subjects.
- Use plain `--fixup`. `--squash`, `--fixup=amend:` and `--fixup=reword:` create
  `squash!` or `amend!` commits, which maiao does not support
  ([recovery](troubleshooting.md#squash-or-amend-commits)).

**If the change may already have merged,** check before you commit a fixup. When
maiao finds the target's `Change-Id` on the target branch, it drops the commit
*and its fixups* from your branch without saying so
([recovery](troubleshooting.md#a-fixup-disappeared)). For a change that has
merged, make a normal commit instead.

## The top commit

Amending works too:

```bash
git commit --amend
git review
```

Keep the [`Change-Id` line](concepts.md#the-change-id): `--amend -m` and `-F`
replace it.

## Change a title or description

Edit the commit message, not the web page. For the top commit, use
`git commit --amend`; for a lower one:

```bash
git rebase -i origin/main     # change "pick" to "reword" on that line
git review
```

Leave the `Change-Id` line in place.

## Squash the fixups

Fixups stay as separate commits in their pull request. To fold them in before
merging:

```bash
git -c sequence.editor=true rebase -i --autosquash origin/main
git review
```

Each squashed commit keeps its `Change-Id`, so the same pull requests are
updated.
