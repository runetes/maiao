# Reorder, insert, split, drop

These are ordinary `git rebase -i` edits. Pull requests follow their `Change-Id`,
so after any of them, run `git review`.

The examples use `origin/main`; use your target branch.

## Reorder

```bash
git rebase -i origin/main     # move the lines
git review
```

The existing pull requests are retargeted to match. If a commit has a `fixup!`
commit, move the two lines together: a fixup left above its target in the list
fails with `unmatched fixups`.

Before pushing, maiao points each pull request whose base is about to change at
the target branch. Without that, a forge can see its commits inside its old base
and close it as merged for good
([why](how-does-it-work.md#why-reordered-pull-requests-are-moved-first)).

## Insert a change in the middle

```bash
git rebase -i origin/main     # add a line "break" where the commit goes
git add <files>
git commit -m "Add input validation"
git rebase --continue
git review
```

A pull request is created for the new commit and those above it are retargeted.

## Combine two changes

In `git rebase -i`, use `fixup` or `squash` on the upper commit. With `squash`,
keep **one** `Change-Id` line in the editor, the one of the pull request you want
to keep. Then close the other pull request yourself, as described under
[Drop a change](#drop-or-withdraw-a-change).

## Split a change

To keep the existing pull request for one half:

```bash
git rebase -i origin/main     # change "pick" to "edit" on the commit
git reset HEAD^
git add <first half>
git commit -C <original-sha>  # reuses the message, Change-Id included
git add <second half>
git commit -m "Second half"   # the hook gives it a new Change-Id
git rebase --continue
git review
```

`<original-sha>` is the hash shown on the `edit` line. If you use a tool that
splits commits, check afterwards that one half still has the original
`Change-Id`.

## Drop or withdraw a change

maiao never closes a pull request or deletes a branch. It only stops updating the
one you dropped.

1. Note the ID before the commit is gone:

   ```bash
   git show -s --format=%B <sha> | grep Change-Id
   ```

2. Remove the commit and restack the rest:

   ```bash
   git rebase -i origin/main     # delete the line
   git review
   ```

3. Close the pull request on your forge, and delete its branch if closing did not:

   ```bash
   git push origin --delete maiao.<Change-Id>
   ```
