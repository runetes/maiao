# Providers and authentication

maiao needs two kinds of access: to the forge's **API**, to create pull requests,
which always takes a token; and to the **Git remote**, to fetch and push, over
HTTPS with the same credential sources or over SSH with your key.

## Which forge is this

| Remote host | Forge |
|---|---|
| `github.com` | `github` |
| `gitlab.com` | `gitlab` |
| `codeberg.org` | `forgejo` |
| `bitbucket.org` | `bitbucket` |
| `origin.cursor.com` | `origin` |

For any other host, set it once for all repositories, or per repository by
leaving out `--global`:

```bash
git config --global maiao.provider gitlab
```

Values: `github`, `gitlab`, `gitea`, `forgejo`, `bitbucket`, `origin`. If it is
unset or misspelled, maiao asks and saves your answer in the repository. A
recognised host cannot be overridden.

If you use several self-hosted forges, set the key per repository.

### Limits for self-hosted forges

- The API is called at `https://<host of the remote>`, on the default port. A
  forge served over plain HTTP, on another port, under a path prefix, or whose
  SSH host name differs from its web host name will not work.
- The repository path must be `owner/repo`, except on GitLab, which allows
  subgroups.

## Where credentials come from

maiao tries these in order and uses the first that answers:

1. the forge's environment variable,
2. `gh auth token` (GitHub only),
3. `$HOME/.netrc`,
4. `git credential fill` (your Git credential helpers),
5. the system password manager.

`$HOME` is the one the command runs with, which in a container, under `sudo` or
in CI may not be your own.

If `git credential fill` finds nothing and you are at a terminal, Git itself
prompts for a username and password before maiao reaches the password manager.
`export GIT_TERMINAL_PROMPT=0` stops that.

## GitHub and GitHub Enterprise

With [GitHub CLI](https://cli.github.com/) installed, sign in with:

```bash
gh auth login --hostname github.com
```

Use your Enterprise hostname instead of `github.com` if applicable. Unless
`GITHUB_TOKEN` is set, maiao asks `gh` for the host's current token when it
creates an API client or authenticates Git over HTTPS. There is no token to
copy into maiao or `.netrc`. The usual GitHub CLI token variables, including
`GH_TOKEN` and `GH_ENTERPRISE_TOKEN` for their respective hosts, also take
precedence over `.netrc`. If `gh` is unavailable, has no token, or times out
after five seconds, maiao tries the remaining sources.

To supply a token directly instead, set `GITHUB_TOKEN` to a token with the
`repo` scope from [github.com/settings/tokens](https://github.com/settings/tokens).

For github.com the API credential is looked up under **`api.github.com`**, and
Git over HTTPS under `github.com`. In `.netrc` you need both:

```
machine api.github.com
  login your-username
  password ghp_...
machine github.com
  login your-username
  password ghp_...
```

The same applies to `git credential` and password manager entries. On GitHub
Enterprise both use the remote's host name; also set `maiao.provider github`.

## GitLab

```bash
export GITLAB_TOKEN=...
```

Use a personal access token with the `api` scope. `.netrc` machine: your GitLab
host.

## Gitea

```bash
export GITEA_TOKEN=...
git config --global maiao.provider gitea
```

In `.netrc`, use the Gitea host as the machine. The credential is sent as basic
auth, so a `login` with an account password also works; prefer a token.

## Forgejo and Codeberg

```bash
export FORGEJO_TOKEN=...
```

For a self-hosted Forgejo, set `maiao.provider forgejo`. `.netrc` works as for
Gitea.

## Bitbucket Cloud

```bash
export BITBUCKET_USERNAME=you@example.com
export BITBUCKET_TOKEN=...
```

or:

```
machine bitbucket.org
  login you@example.com
  password ...
```

Give the credential read and write access to repositories and pull requests.
maiao sends it as basic auth, for the API and for Git over HTTPS alike. If
Bitbucket expects different usernames for the two, use an SSH remote.

Bitbucket Cloud has no drafts here and cannot reopen a declined pull request.
Self-hosted Bitbucket (Data Center) is not supported.

## Cursor Origin (beta)

Sign in with the Origin CLI, whose Git credential helper maiao picks up through
`git credential fill`:

```bash
origin auth login
```

or set `ORIGIN_TOKEN`.

## SSH remotes

You still need a token for the API.

maiao reads `~/.ssh/config`, so an `IdentityFile` is used with or without an
agent, and `IdentitiesOnly` is honoured. The SSH library it uses does not
understand every option. If your config has one it does not (for example
`ForwardAgent`, `ProxyJump` or `ProxyCommand`, even under `Host *`), maiao ignores
the whole file and uses the SSH agent only. `-v 3` says when this happens. Move
the option under the hosts that need it, or `ssh-add` your key.

That applies to what maiao itself does: fetching, and the host key checks below. The
push is `git push`, run with your own `ssh`, so it follows your whole configuration,
`ProxyJump` included, and it waits for the server to finish as `git push` does.

### Host keys

For a host missing from `~/.ssh/known_hosts`, maiao offers to add it with
`ssh-keyscan`. Check the fingerprint against what your forge publishes.

Without a terminal it fails instead. Record the key when you build the machine or
image:

```bash
ssh-keyscan github.com >> ~/.ssh/known_hosts
```

`--trust-new-ssh-hosts`, or `MAIAO_TRUST_NEW_SSH_HOSTS=1`, accepts whatever key an
unknown host offers first. It is off by default and never applies to a **changed**
key; for that, see
[Troubleshooting](troubleshooting.md#ssh-host-key-mismatch).

## Password managers

If nothing else provides a credential, maiao asks for a username and token once
and stores them:

| Platform | Backends, in order |
|---|---|
| macOS | Keychain, [pass](https://www.passwordstore.org) |
| Linux | secret-service (GNOME Keyring), KWallet, pass |
| Windows | Windows Credential Manager |

```bash
git config --global maiao.keyring enabled
```

| `maiao.keyring` | Behaviour |
|---|---|
| `auto` (default) | use a password manager if the machine has one |
| `enabled` | same, with an encrypted file store in `~/.maiao/keyring` (passphrase prompted) when it has none |
| `disabled` | never use one |

Entries are stored under the service name `maiao`, as `<host>-credentials`. The
macOS Keychain needs a binary built with cgo; Homebrew and release binaries are.

The password manager can prompt even in [batch mode](automation.md#batch-mode).
On unattended machines set `maiao.keyring disabled`.
