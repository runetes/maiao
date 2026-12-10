# CI, scripts and coding agents

## Set up an unattended machine

```bash
export GITHUB_TOKEN=...                           # the forge's variable
export GIT_TERMINAL_PROMPT=0                      # Git must not ask either
git review install --global                       # hook, without questions
git config --global maiao.keyring disabled        # no password manager prompt
git config --global maiao.provider gitea          # self-hosted forges only
git config --global rebase.autoStash true         # tolerate uncommitted edits
ssh-keyscan git.example.com >> ~/.ssh/known_hosts # SSH remotes only
```

Also make sure `sequence.editor` and `GIT_SEQUENCE_EDITOR` are
[not set](troubleshooting.md#the-rebase-succeeds-but-no-pull-request-is-created).

## Batch mode

When stdin is not a terminal, maiao does not ask questions: it fails and names the
setting that would have answered. Force it either way with `--batch` or
`--batch=false`. It never assumes an answer and skips no verification.

Batch mode covers maiao's own questions, not those of Git's credential helpers or
a password manager, hence the two settings above.

## Output streams

Progress, prompts and errors go to stderr. stdout carries only machine-readable
output, so you can redirect them separately.

## Exit statuses

| Status | `error.kind` | Meaning | What to do |
|---|---|---|---|
| 0 | | The review completed, possibly with nothing to review | |
| 1 | `error` | Any other failure, including bad arguments | Read stderr |
| 2 | `auth` | No usable credentials, or the host rejected them | Fix the token; retrying alone will not help |
| 3 | `rebase_incomplete` | The rebase did not finish; nothing was submitted | See below |
| 4 | `input_required` | An answer was needed and there was no terminal | Apply the setting named in the message |
| 5 | `host_key_mismatch` | The SSH host key differs from the one on record | Stop and [verify it](troubleshooting.md#ssh-host-key-mismatch) |

On status 3, look at `git status`:

- **A rebase is in progress** (conflict): resolve, `git add`, then
  `git rebase --continue`. That finishes the review; do not run `git review`
  first.
- **No rebase is in progress** (for example a dirty tree stopped it from
  starting): commit or stash, then run `git review` again.

The error message says `git rebase --continue` in both cases.

## JSON output

```bash
git review --json
```

```json
{
  "changes": [
    {
      "change_id": "Idf5736140f379509c6294e0e31f955871fb47a51",
      "branch": "maiao.Idf5736140f379509c6294e0e31f955871fb47a51",
      "url": "https://gitea.example.com/me/demo/pulls/1",
      "id": "1",
      "status": "updated"
    }
  ]
}
```

| Field | Meaning |
|---|---|
| `changes` | One entry per pull request, bottom of the stack first. `[]` when there is nothing to review |
| `changes[].change_id` | The `Change-Id`; use it to match entries between runs |
| `changes[].branch` | The review branch |
| `changes[].url` | The pull request page |
| `changes[].id` | The forge's number, as a string |
| `changes[].status` | `created` or `updated` |
| `stack_id` | The native stack, when the forge recorded one. Otherwise absent |
| `error` | Absent on success |
| `error.kind`, `error.code` | The failure class and the exit status |
| `error.message` | The text also printed on stderr |

A failed run can still list pull requests it created before failing:

```json
{
  "changes": [],
  "error": {
    "kind": "input_required",
    "code": 4,
    "message": "..."
  }
}
```

An invalid command line (unknown flag, too many arguments, bad `-v`) prints usage
on stderr and **no JSON**.

```bash
result=$(git review --json)
status=$?
echo "$result" | jq -r '.changes[]?.url'
exit "$status"
```

## The agent skill

maiao ships a skill that teaches coding agents this workflow: shaping commits,
fixups, withdrawing a change, exit statuses. Install the copy embedded in your
binary:

```bash
git review install --skill                    # every agent detected for your user
git review install --skill --harness cursor   # one agent
git review install --skill --harness claude . # this project, in .claude/skills
git review install --skill some/dir           # into some/dir/skills/git-review
```

With nothing detected it installs into `~/.agents/skills`. Agent names are listed
in the [reference](reference.md#git-review-install). Installing **replaces** the
`git-review` skill directory. The last line of `SKILL.md` records the maiao
version; reinstall after upgrading.

Claude Code can also install it as a plugin, then invoke it as
`/maiao:git-review`:

```
/plugin marketplace add runetes/maiao
/plugin install maiao@maiao
```

In a marketplace manifest of your own, use:

```json
{
  "name": "maiao",
  "source": {
    "source": "git-subdir",
    "url": "https://github.com/runetes/maiao.git",
    "path": "skills/maiao"
  }
}
```

The plugin follows the repository, so it can describe a newer maiao than the one
installed.
