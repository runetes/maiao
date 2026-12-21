# How does it work

Internals, for the curious and for contributors. To use maiao you only need
[Concepts](concepts.md).

## A run, step by step

The code is in [`pkg/maiao/review.go`](../pkg/maiao/review.go).

1. **Hook check.** [`pkg/cmd/review.go`](../pkg/cmd/review.go) makes sure
   commits can get a `Change-Id`.
2. **Provider and target.** The forge type is derived from the remote's host or
   `maiao.provider`, and an API client is created. The target branch is resolved.
3. **Fetch** the remote, and find the merge base of the remote target branch and
   `HEAD`.
4. **Rebase?** Needed if the remote target is ahead of the merge base, a change
   has no ID, or a commit's parent is not the previous commit of the stack.
5. If so, maiao runs `git rebase -i --onto <remote target> <merge base>` with its
   own list of steps: merged changes left out, fixups after their targets,
   `reword` for commits without an ID so that the hook runs, and a last `exec`
   step that runs maiao again. That nested run does the submission, which is why
   finishing a conflicted rebase by hand completes the review.
6. **Group** commits into changes, walking from `HEAD` down and attaching each
   `fixup!` to the nearest commit below with the same subject.
7. **Find** the existing pull request of each change by its head branch, and move
   aside those whose base will change (below).
8. **Push** all branches in one forced push, refspecs
   `<last commit of change>:refs/heads/maiao.<Change-Id>`.
9. **Create** missing pull requests, then **update** every one with its title,
   description and base.
10. **Register** the native stack, if the forge has one.

With `--json`, the nested run hands its result back to the outer process through
a temporary file.

## Providers

Each forge implements the `PullRequester` interface in
[`pkg/api/pullRequester.go`](../pkg/api/pullRequester.go):

| Forge | Code | API authentication |
|---|---|---|
| GitHub | [`pkg/api/github.go`](../pkg/api/github.go), REST, GraphQL for "ready" | bearer token |
| GitLab | [`pkg/gitlab`](../pkg/gitlab), REST v4 | `PRIVATE-TOKEN` |
| Gitea | [`pkg/gitea`](../pkg/gitea), REST v1 | basic auth when there is a username |
| Forgejo | [`pkg/forgejo`](../pkg/forgejo), shares the Gitea client | as Gitea |
| Bitbucket Cloud | [`pkg/bitbucket`](../pkg/bitbucket), REST 2.0 | basic auth |
| Cursor Origin | [`pkg/origin`](../pkg/origin), REST | bearer token |

Descriptions use HTML `<details>` blocks, except on Bitbucket, where they use
Markdown headings.

Gitea's list endpoint cannot filter by head branch, so maiao pages through the
repository's pull requests, up to 20 pages of 50. A closed pull request older than
that is not found and a new one is opened.

## Why reordered pull requests are moved first

A forge can mark a pull request merged as soon as its head commits are contained
in its base branch. Take a stack `main, A, B, C` reordered to `main, A, C, B`.
`C`'s pull request still names `maiao.B` as base, and the push makes `maiao.B`
contain `C`. The pull request closes as merged, and it cannot be reopened.

So before pushing, maiao retargets each pull request whose base is about to change
to the branch the whole stack is based on, which cannot contain any of the
stack's commits. Pull requests whose base does not change are left alone. The real
bases are set after the push.

If the forge answers the retarget as a success but reports the old base, maiao
stops before pushing anything.

## Closed pull requests

The lookup asks for pull requests in every state, preferring an open one.

| State | What happens |
|---|---|
| open | reused, moved aside first if its base will change |
| closed | reopened after the push, on the right base |
| merged | a new one is opened, and stderr says where the old conversation is |

| Forge | How a closed one is reopened |
|---|---|
| GitHub | base moved first, then reopened, so a stale base cannot close it again |
| Gitea, Forgejo | one `PATCH` with state and base |
| GitLab | reopened, then retargeted; closed again if the retarget is refused |
| Bitbucket | not possible, a new one is created |
| Cursor Origin | one `PATCH` |

If reopening fails, a new pull request is opened.

## Stacks GitHub owns

GitHub owns the base branches of a registered
[native stack](https://docs.github.com/en/rest/pulls/stacks) and refuses to move
them. Its API cannot remove or reorder one entry; it can only append or dissolve.
So when pull requests have to be moved, maiao dissolves the stacks holding them,
and registers the stack again at the end of the run, in the new order. Pull
requests that cannot be unstacked, such as those queued for merge, keep their base
and the run stops as described above.

## Pushing over SSH

git reports a push successful *before* it runs `post-receive`, and that hook is where
Gitea and Forgejo record what was pushed. They tie the process serving the push to the
SSH session and kill it when the client closes the session. go-git closes the session
and the connection as soon as it has decoded the report, in an internal package with no
hook before it (`plumbing/transport/internal/common`, `ReceivePack`, in 5.16.2 and
5.19.4). The branch then exists in git and not in the forge: its branches API answers
404 and a later push does not update the pull request.

So over SSH `push` (`pkg/maiao/sshpush.go`) runs `git push` in the repository. git and
the `ssh` it starts wait for the server to end the session, as they do for any push, and
maiao carries no SSH connection code of its own. The credentials of the review are not
used for the push: `ssh` finds keys, agent and configuration as it does for git. A ref
which must still be where the review left it is pushed with `--force-with-lease`, and
the others with a leading `+`, because a plain `--force` would override the lease.

Over HTTP(S) the push is `git push` too, given the credential of the review through a
credential helper which reads it from the environment of that one command, so it is on
neither the command line nor in a file. With no credential, go-git pushes. Whether an
HTTP push can lose a branch is not established: go-git's own HTTPS push recorded every
branch in 5 of 5 reviews against Gitea 28.4.0. It waits for the server as the SSH push
does, which is what a forge that kills the work when the client leaves would need.
Other remotes are pushed with go-git.

## Parallel runs

Worktrees share one config file, where maiao caches the stacks API probe. Two
runs can overwrite each other's entry; it is the same fact about the remote
either way. Two runs on the same changes both force-push, and the last one wins.
