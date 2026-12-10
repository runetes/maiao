# Drafts, topics and target branches

## Drafts

```bash
git review -w     # --work-in-progress
git review -W     # --ready
```

Both apply to every pull request in the stack. For a single one, start its commit
subject with `WIP: ` or `Draft: `; the prefix is removed from the title and the
pull request is marked the way the forge does it.

What `-w` does to a pull request that **already exists** depends on the forge:

| Forge | Draft is | `-w` on an existing one | A later run without `-w` |
|---|---|---|---|
| GitHub | a flag | no effect | stays as it is; `-W` marks it ready |
| Cursor Origin | a flag | makes it a draft | stays as it is; `-W` marks it ready |
| GitLab | `Draft:` title | makes it a draft | **marks it ready** |
| Gitea, Forgejo | `WIP:` title | makes it a draft | **marks it ready** |
| Bitbucket Cloud | not supported | ignored, with a warning at `-v 2` and above | |

Titles are rewritten on every run, so on GitLab, Gitea and Forgejo pass `-w` each
time, or keep `WIP:` in the commit subject until the change is ready.

## Target branch

```bash
git review release-2.x
```

Without an argument, maiao uses the first of:

1. `init.defaultBranch` set in the **repository's own** config,
2. the forge's default branch,
3. the remote's `HEAD`,
4. `master`.

Number 1 surprises people: if you set `init.defaultBranch` locally, it wins over
the forge. Name the branch to be explicit.

The target is not remembered. A stack aimed at a release branch needs
`git review release-2.x` every time.

## Remote

maiao uses `origin`. If you name a target branch and your local branch of that
name tracks another remote, that remote is used. To choose:

```bash
git review --remote upstream
```

The remote must have exactly one URL. Review branches are pushed to it and the
pull requests are opened in the same repository, so opening them from a fork
against another repository is not supported.

## Topics

```bash
git review --topic checkout-v2     # or -t
```

Adds a "Broader related changes" section to every description, with a search
link for the topic, to tie together changes in several repositories. It changes
nothing else. Because descriptions are rewritten, pass `-t` on every run.

## Several stacks

One local branch is one stack. For independent work, make another branch from
`main`. If two local branches share commits, the shared commits keep one pull
request each, and whichever branch you reviewed last decides what its description
and target say.

## Skip the rebase

`git review -R` (`--no-rebase`) submits your commits as they are. Every commit
needs a `Change-Id`, and you are responsible for their order, including where
`fixup!` commits sit.
