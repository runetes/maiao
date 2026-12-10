# Reference

## git review

```
git review [<targetBranch>] [flags]
```

Submits every commit on `HEAD` that is not on the target branch. The
[default target](drafts-topics-branches.md#target-branch) and
[remote](drafts-topics-branches.md#remote) are described separately.

| Flag | Default | Effect |
|---|---|---|
| `-C`, `--path <dir>` | `.` | Repository to review |
| `--remote <name>` | see above | Remote to use |
| `-R`, `--no-rebase` | off | Do not rebase |
| `-w`, `--work-in-progress` | off | [Draft](drafts-topics-branches.md#drafts) |
| `-W`, `--ready` | off | Mark ready |
| `-t`, `--topic <name>` | none | Add a [topic](drafts-topics-branches.md#topics) to descriptions |
| `--json` | off | [JSON result](automation.md#json-output) on stdout |
| `--batch` | on when stdin is not a terminal | Never prompt |
| `--trust-new-ssh-hosts` | off | Accept the key of an unknown SSH host |
| `-v`, `--verbose <0-5>` | `0` | Logging: 0 fatal, 1 error, 2 warning, 3 info, 4 debug, 5 trace |
| `--debug` | off | Accepted, but does nothing |
| `-h`, `--help` | | Help |
| `--version` | | Version |

Exit statuses are in [Automation](automation.md#exit-statuses).

## git review install

```
git review install [directory] [flags]
```

Without `--skill`, installs the `commit-msg` hook in the current repository (or
`-C <dir>`). It prints nothing when a plain install succeeds.

| Flag | Effect |
|---|---|
| `--global` | Install for [every repository](getting-started.md#1-install-the-commit-msg-hook) |
| `--force` | [Replace another tool's hook](hooks-and-worktrees.md#when-another-tool-owns-the-commit-msg-hook) |
| `--skill [dir]` | Install the [agent skill](automation.md#the-agent-skill) instead of the hook |
| `--harness <names>` | With `--skill`: comma-separated agents, or `all` |

`directory` is accepted only with `--skill`.

Agent names: `agents`, `claude`, `cline`, `codex`, `copilot`, `cursor`, `droid`,
`gemini`, `goose`, `kilo`, `opencode`, `pi`, `windsurf`. With a directory, the
skill goes into that project's `.claude`, `.goose`, `.pi` or `.windsurf` folder
for those agents, and into `.agents` for the others.

## Other commands

| Command | Effect |
|---|---|
| `git review version` | Print the version |
| `git-review completion bash\|zsh\|fish\|powershell` | Print a completion script |
| `git-review help [command]` | Help |

`add-change-id-editor` is a hidden command that maiao runs during its rebase.

## Git configuration

| Key | Default | Read from | Effect |
|---|---|---|---|
| `maiao.provider` | unset | any scope | [Forge type](providers.md#which-forge-is-this) for unrecognised hosts |
| `maiao.autoInstallHook` | false | any scope | Install the hook without asking |
| `maiao.keyring` | `auto` | any scope | `auto`, `enabled` or `disabled`; booleans also work. See [Password managers](providers.md#password-managers) |
| `maiao.useNativeStack` | `auto` | **repository only** | `auto`: register [native stacks](concepts.md#native-stacks) when available. `true`: also warn when not (visible at `-v 2`). `false`: never touch stacks |
| `maiao.stackApiAvailable` | written by maiao | repository | Cached answer of the stacks API probe |
| `maiao.stackApiCheckedAt` | written by maiao | repository | When it was asked (Unix time); reused for 24 hours |

`maiao.useNativeStack=false` also stops maiao dissolving stacks, so reordering a
stack GitHub has registered then fails instead of pushing.

Git settings that change what maiao does:

| Key | Effect |
|---|---|
| `init.defaultBranch` (repository only) | Overrides the forge's default target branch |
| `init.templateDir` | Where `install --global` puts the hook |
| `core.hooksPath` | Where the hook is installed |
| `branch.<name>.remote` | Remote used when you name branch `<name>` as target |
| `rebase.autoStash` | Lets maiao rebase with uncommitted changes |
| `sequence.editor` | **Must be unset**, or maiao's rebase submits nothing |
| `gerrit.createChangeId` | `false` stops the hook adding IDs, which breaks maiao |
| `gerrit.reviewUrl` | Makes the hook write `Link:` instead of `Change-Id:`, which maiao does not read |

## Environment variables

| Variable | Effect |
|---|---|
| `GITHUB_TOKEN`, `GITLAB_TOKEN`, `GITEA_TOKEN`, `FORGEJO_TOKEN`, `BITBUCKET_TOKEN`, `ORIGIN_TOKEN` | Token for that forge |
| `BITBUCKET_USERNAME` | Username sent with `BITBUCKET_TOKEN` |
| `MAIAO_TRUST_NEW_SSH_HOSTS` | `1`, `true`, `yes` or `on`: as `--trust-new-ssh-hosts` |
| `HOME` | Where `.netrc`, `.ssh` and skill directories are looked for |
| `XDG_CONFIG_HOME` | Base of the hook template directory, and of the `goose` and `opencode` skill directories |
| `CLAUDE_CONFIG_DIR`, `CODEX_HOME` | Move the `claude` and `codex` skill directories |
| `GIT_SEQUENCE_EDITOR` | **Must be unset**, as `sequence.editor` |
| `GIT_TERMINAL_PROMPT` | `0` stops `git credential fill` prompting |
| `SSH_AUTH_SOCK` | SSH agent |

`MAIAO_RESULT_FILE` and `MAIAO_REBASE_ARGUMENTS` are used by maiao to talk to
itself across the rebase. Do not set them.

## Files maiao writes

| Path | What |
|---|---|
| the repository's hooks directory | `commit-msg`, or `maiao-commit-msg` beside another tool's |
| `$XDG_CONFIG_HOME/maiao/template` or `~/.config/maiao/template` | Hook template for `--global` |
| the repository's Git config | provider answer, stacks cache |
| `~/.ssh/known_hosts` | host keys you accept |
| `~/.maiao/keyring` | encrypted file store, with `maiao.keyring enabled` only |

## Behaviour to know about

maiao fetches and pushes with its own Git library, so your `pre-push` hook does
not run.
