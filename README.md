<h1 align="center">Drafty</h1>

<p align="center"><a href="#drafty-version-control">Drafty Version Control</a> | <a href="#breeze-for-drafty">Breeze For Drafty</a></p>

<div align="center">

| Tool | Version | Description |
| --- | --- | --- |
| Drafty Version Control | 1.2.0 | Lightweight version control, alternative to Git, |
| Breeze For Drafty | 1.0.0 | Typed, encrypted environment variable manager |

</div>

<p align="center">
  <a href="https://github.com/hey-arofia/drafty/releases"><img src="https://img.shields.io/github/v/release/hey-arofia/drafty?style=for-the-badge" alt="Latest release"></a>
  <a href="https://go.dev/"><img src="https://img.shields.io/github/go-mod/go-version/hey-arofia/drafty?style=for-the-badge" alt="Go version"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/hey-arofia/drafty?style=for-the-badge" alt="License"></a>
  <a href="https://github.com/hey-arofia/drafty/releases"><img src="https://img.shields.io/github/downloads/hey-arofia/drafty/total?style=for-the-badge" alt="Total downloads"></a>
</p>

## Drafty Version Control

drafty is a lightweight, snapshot-based version control tool written in Go.

It tracks local files, stores file content by SHA-256 hash, and compares the working directory with JSON snapshot manifests. It does not provide staging areas, branches, or detached HEAD states.

## Features

- Creates snapshots directly from the working directory.
- Snapshots selected files or folders without touching the rest of the latest manifest.
- Uses sequential snapshot IDs.
- Deduplicates file content under `.drafty/objects/`.
- Stores snapshot metadata and history as JSON.
- Detects added, modified, and deleted files.
- Displays text and binary file differences.
- Restores earlier snapshots.
- Creates an automatic safety snapshot before restoring dirty tracked files.
- Supports ordered ignore patterns and negations through `.drafty/.draftignore`.
- Builds native binaries for Windows, macOS, and Linux.
- Finds repositories initialized in parent directories.
- Updates itself from official GitHub releases with SHA-256 verification.

## Requirements

Building drafty from source requires a Go toolchain compatible with the version declared in `go.mod`.

## Installation

### Build from Source

From the project root:

```bash
go build -o drafty.exe ./cmd/drafty
go build -o breeze.exe ./cmd/breeze
```

This builds the `drafty` and `breeze` CLI binaries. On macOS or Linux, omit the `.exe` extension.

Move the executable to a directory in your system `PATH` to invoke it from other directories.

To build raw binaries and archives for both CLIs on all supported platforms, plus a `checksums.txt` file:

```powershell
.\build.ps1
```

### Prebuilt Archives

The distribution directory contains platform-specific archives (found in releases):

- Windows (x64): `drafty-windows-amd64.zip`, `breeze-windows-amd64.zip`
- macOS (Apple Silicon): `drafty-macos-arm64.tar.gz`, `breeze-macos-arm64.tar.gz`
- macOS (Intel): `drafty-macos-amd64.tar.gz`, `breeze-macos-amd64.tar.gz`
- Linux (x64): `drafty-linux-amd64.tar.gz`, `breeze-linux-amd64.tar.gz`

SHA-256 checksums for these archives are in `dist/checksums.txt`.

Extract the executable for your platform and place it in your `PATH`.

On macOS and Linux, archive executables need executable permissions:

```bash
chmod +x drafty
```

## Usage

Initialize a repository:

```bash
drafty init
```

Create a snapshot:

```bash
drafty snap -m "initial setup"
```

By default, `snap` exits with an error when tracked files have not changed. Use `--force` to save an empty or otherwise unchanged snapshot.

Snapshot only selected files or folders:

```bash
drafty snap main.go docs/ -m "update docs"
drafty snap -m "remove old notes" notes.txt
```

Paths can appear before or after `-m`. A selective snapshot starts from the latest snapshot, updates or removes the specified paths, and leaves everything else at its previous hashes. Paths outside the repository, excluded by `.draftignore`, or missing from both the working tree and the latest snapshot are rejected.

Check working-tree changes:

```bash
drafty status
```

View differences against the latest snapshot:

```bash
drafty diff
drafty diff main.go
drafty diff 1
drafty diff 1 3
drafty diff --no-color
```

With no arguments, `diff` compares the latest snapshot to the working tree. It can also compare that snapshot or another snapshot to the working tree, compare two snapshots, or limit output to one file. Text files are shown as line changes, binary files are identified without dumping content, and terminal output is colored unless `--no-color` is used or color is unavailable.

View snapshot history:

```bash
drafty log
```

Restore a snapshot:

```bash
drafty go 1
```

When tracked files are dirty, `drafty go` creates a forced safety snapshot named `auto: before drafty go #<id>` before restoring the requested snapshot.

Undo unsaved changes:

```bash
drafty undo
drafty undo -y
drafty undo main.go
drafty undo main.go -y
```

`undo` restores the latest snapshot and asks for confirmation. With a file argument, it restores or removes only that file. Use `-y` to skip confirmation.

Manage or amend snapshots:

```bash
drafty amend -m "updated message"
drafty drop 2
drafty drop 2 -y
drafty gc
```

Amend updates only the latest snapshot. Drop asks for confirmation unless `-y` is supplied and updates the latest snapshot ID if the dropped snapshot was latest. Garbage collection removes object blobs that are no longer referenced by any snapshot.

Update drafty:

```bash
drafty update
drafty update --check
```

`update` downloads the official archive for your platform from GitHub, verifies its SHA-256 checksum, and replaces the running executable. On Windows, the previous executable is saved as `drafty.exe.old` and removed on the next run. Use `--check` to report whether a newer release is available without downloading it.

## Commands

| Command | Description |
| :--- | :--- |
| `drafty init` | Initialize `.drafty/` in the repository root. |
| `drafty snap -m "msg"` | Create a snapshot of tracked files. |
| `drafty snap [paths...] -m "msg"` | Create a snapshot merged from selected files or folders. |
| `drafty snap -m "msg" --force` | Create a snapshot even when no tracked files changed. |
| `drafty status` | List added, modified, and deleted files relative to the latest snapshot. |
| `drafty diff [file]` | Compare the working tree with the latest snapshot, optionally for one file. |
| `drafty diff <id>` | Compare snapshot `<id>` with the working tree. |
| `drafty diff <id1> <id2>` | Compare two snapshots directly. |
| `drafty diff --no-color [file or id...]` | Disable colored diff output. |
| `drafty log` | Print snapshot history in reverse chronological order. |
| `drafty go <id>` | Restore a snapshot and save dirty tracked files in an automatic safety snapshot first. |
| `drafty undo` | Discard unsaved changes and restore the latest snapshot after confirmation. |
| `drafty undo -y` | Restore the latest snapshot without confirmation. |
| `drafty undo [file] [-y]` | Restore or remove one file relative to the latest snapshot. |
| `drafty amend -m "msg"` | Replace the message of the latest snapshot. |
| `drafty drop <id>` | Remove a snapshot after confirmation. |
| `drafty drop <id> -y` | Remove a snapshot without confirmation. |
| `drafty gc` | Remove unreferenced object blobs. |
| `drafty update` | Download, verify, and install the latest release. |
| `drafty update --check` | Report whether a newer release is available without downloading it. |
| `drafty version` | Print the installed drafty version. |

## Breeze For Drafty

Breeze manages typed environment values, validates them before launch, encrypts schema-marked secrets, and injects decrypted values into child processes without writing plaintext to disk. Its configuration and commands work nearly identically with Git, Drafty, and other version control tools.

When Git is available, Breeze automatically layers `.breeze.<branch>` over `.breeze`; slashes in branch names become hyphens in the override filename. Set `BREEZE_WORKSPACE` to select an explicit workspace; it takes precedence over the current Git branch and also provides workspace overrides in Drafty-only or non-Git projects.

By default, Git ignores `.breeze`, workspace override files, and `.breeze.key`. `.breeze.schema` and `.breeze.example` remain trackable, so share the schema and safe example values without publishing local secrets.

Initialize a `.breeze` file and its schema, list configured keys with their values masked, and validate the configuration:

```bash
breeze init
breeze list
breeze check
```

`.breeze` accepts `KEY = value` lines, `#` comments, inline comments, quoted values, and quoted multiline values. `.breeze.schema` declares types using `KEY: type`; declarations are required unless marked optional with `?`. Defaults use `= value`. Supported types are `string`, `int`, `bool`, `url`, and `secret`. Enum values are quoted and separated with `|`. For example:

```text
APP_ENV = development
API_TOKEN = "keep this value private"
WELCOME = "Hello
from Breeze"
```

```text
APP_ENV: string
PORT?: int = 8080
ENABLED: bool = true
DATABASE_URL: url
API_TOKEN: secret
NODE_ENV: "dev" | "staging" | "prod" = "dev"
```

`breeze check` validates the merged base and workspace configuration, accepts defaults for missing declarations without changing `.breeze`, and reports missing required keys, invalid values, and keys not declared in the schema.

Generate a local AES-256 master key, encrypt only values declared as `secret`, and decrypt them when needed:

```bash
breeze keygen
breeze encrypt
breeze decrypt
```

`.breeze.key` is added to `.gitignore` and, when present, `.drafty/.draftignore`. Keep a secure backup of this key; encrypted values cannot be recovered without it. Set `BREEZE_MASTER_KEY` to a 64-character hexadecimal or base64-encoded 32-byte key to use an externally managed key instead of `.breeze.key`.

Run a child application with validated values from `.breeze`:

```bash
breeze run -- my-app --flag
```

Encrypted secrets are decrypted in memory and passed through the child process environment; `.breeze` remains unchanged. Existing environment variables take precedence over values in `.breeze`, and `BREEZE_MASTER_KEY` is not passed to the child. Breeze forwards interrupt and termination signals and returns the child exit status.

Check configurations for plaintext secrets before saving them:

```bash
breeze scan
```

In Git repositories, `scan` inspects staged Breeze configuration files, including files explicitly added despite ignore rules, and rejects plaintext values declared as `secret`, as well as a `.breeze.key` tracked in the index. Drafty has no staging area and snapshots directly from the working directory, so Breeze scans the workspace's `.breeze` files and verifies that `.breeze.key` is excluded by `.drafty/.draftignore`. This repository-root detection and automatic Drafty ignore integration make Breeze safer to use with Drafty while keeping its normal configuration workflow compatible with other version control tools.

Use `breeze --help` for command usage and `breeze --version` to print the Breeze version.

## Repository Layout

```text
.drafty/
  .draftignore
  config.json
  history.json
  snapshots/
  objects/
```

- `config.json` contains the latest snapshot ID.
- `history.json` contains snapshot history.
- `snapshots/` contains one JSON manifest per snapshot.
- `objects/` contains files addressed by their SHA-256 hashes.
- `.draftignore` defines files and directories excluded from snapshots.

`.drafty/` and `.git/` are always excluded. `.drafty/.draftignore` is created during initialization.

## Ignore Patterns

The default `.drafty/.draftignore` contains patterns for build artifacts, temporary files, editor backups, logs, dependencies, and platform metadata. Pattern matching uses Go path matching against file and directory names.

The ignore parser skips blank lines and lines beginning with `#`. Rules are evaluated from top to bottom, and later rules override earlier ones, so a negated rule beginning with `!` can re-include a file matched by an earlier pattern. Directory patterns should end with `/`. Common examples include:

```text
.git/
*.exe
*.log
!important.log
node_modules/
.DS_Store
Thumbs.db
```

Once a directory is ignored, files inside it remain skipped even if a later file-level negation matches. Un-ignore the directory itself with a rule such as `!node_modules/` before re-including nested files.

## License

MIT License. See [LICENSE](LICENSE) for details.