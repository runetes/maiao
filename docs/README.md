# maiao documentation

`git review` turns each commit on your branch into its own pull request (merge
request on GitLab), stacked on the one below. These pages explain how to use it.

## Where to start

**You have never used stacked reviews.** Read [Concepts](concepts.md), then do
the [quick start](quick-start.md).

**You want it running now.** [Getting started](getting-started.md) is the short
checklist.

**You have a stack under review.**
[Answer review comments](updating-changes.md),
[reorder, insert, split or drop changes](restructuring.md),
[merge the stack](merging.md).

**You are setting up CI or a coding agent.** [Automation](automation.md).

**Something failed.** [Troubleshooting](troubleshooting.md).

## All pages

Setup:

- [Installation](installation.md)
- [Getting started](getting-started.md)
- [Providers and authentication](providers.md): tokens, self-hosted forges, SSH

Learning:

- [Quick start](quick-start.md): from nothing to a merged first change
- [Concepts](concepts.md)

Daily use:

- [Answer review comments](updating-changes.md)
- [Reorder, insert, split, drop](restructuring.md)
- [Merge a stack](merging.md)
- [Drafts, topics and target branches](drafts-topics-branches.md)
- [Worktrees and hook managers](hooks-and-worktrees.md)

Looking things up:

- [Reference](reference.md): commands, flags, git config keys, environment
  variables
- [Automation](automation.md): batch mode, exit statuses, JSON output, agent
  skill
- [Troubleshooting](troubleshooting.md)
- [How does it work](how-does-it-work.md): internals
- [Pricing](pricing.md)

## About the name

maiao encourages small, tidy commits, so it is named after a tiny island.

![Aerial view of Maiao, a small island with two lagoons](img/inspired.jpg)

## Further reading on stacked diffs

- [Stacked Diffs Versus Pull Requests](https://jg.gg/2018/09/29/stacked-diffs-versus-pull-requests/),
  Jackson Gabbard
- [Graphite's guide to stacked diffs](https://graphite.dev/guides/stacked-diffs)
- [The Pragmatic Engineer on stacked diffs](https://newsletter.pragmaticengineer.com/p/stacked-diffs)
  (paywalled)
