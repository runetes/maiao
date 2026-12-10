# Installation

maiao is one binary called `git-review`. Git runs any `git-<name>` program on
your `PATH` as `git <name>`, so once it is there, `git review` works.

## What you need

- A recent Git. The commit hook uses `git interpret-trailers --no-divider`,
  which old releases do not have.
- A POSIX shell to run the hook. Git for Windows ships one.
- `ssh-keygen` and `ssh-keyscan` if you use SSH remotes.
- A repository on [a supported forge](providers.md) and a token for it.

## Homebrew (macOS and Linux)

```bash
brew tap runetes/maiao https://github.com/runetes/maiao.git
brew install maiao
```

The formula builds from source and installs shell completions. It conflicts with
the OpenStack `git-review` formula. `brew install --HEAD maiao` builds the tip of
`main`.

### Coming from the Adevinta tap

```bash
brew untap adevinta/maiao
brew tap runetes/maiao https://github.com/runetes/maiao.git
brew reinstall maiao
```

## Release binary

The [releases page](https://github.com/runetes/maiao/releases) carries:

| System | File |
|---|---|
| macOS | `git-review-Darwin-arm64`, `git-review-Darwin-amd64` |
| Linux | `git-review-Linux-amd64`, `-arm64`, `-arm`, `-386` |
| Windows | `git-review-windows-amd64`, `-arm64`, `-386` |

Each has a `.sha256sum` file holding only the hash, so compare the two by eye.
For Linux on x86-64:

```bash
curl -fLO https://github.com/runetes/maiao/releases/latest/download/git-review-Linux-amd64
curl -fLO https://github.com/runetes/maiao/releases/latest/download/git-review-Linux-amd64.sha256sum
cat git-review-Linux-amd64.sha256sum
sha256sum git-review-Linux-amd64
sudo install -m 0755 git-review-Linux-amd64 /usr/local/bin/git-review
```

On macOS use `shasum -a 256`, and if you downloaded with a browser, remove the
quarantine flag:

```bash
xattr -d com.apple.quarantine /usr/local/bin/git-review
```

On Windows, rename the file to `git-review.exe` and put its folder on your
`PATH`.

## From source

You need the Go version named in [`go.mod`](../go.mod).

```bash
git clone https://github.com/runetes/maiao.git
cd maiao
go build -o git-review ./cmd/maiao
```

`go install github.com/runetes/maiao/cmd/maiao@latest` also works, with two
differences: the binary is named `maiao`, so rename it to `git-review`, and
release tags are named `maiao-vX.Y.Z`, which Go does not read as versions, so
`@latest` is the tip of `main`.

A binary built this way reports version `1.2.3-dev`. On macOS keep cgo enabled,
or the binary cannot use the Keychain.

## Check it

```bash
git review version
git review -h
```

Use `git review -h` for help. `git review --help` makes Git look for a manual
page, which maiao does not install.

## Shell completion

Homebrew installs it. Otherwise `git-review completion bash|zsh|fish|powershell`
prints a script; `git-review completion <shell> -h` says where to put it.

## Next

[Getting started](getting-started.md) or the [quick start](quick-start.md).
