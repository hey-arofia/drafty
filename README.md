<h1 align="center">drafty</h1>

<p align="center">
  <a href="https://github.com/hey-arofia/drafty/releases"><img src="https://img.shields.io/github/v/release/hey-arofia/drafty?style=for-the-badge" alt="Latest release"></a>
  <a href="https://go.dev/"><img src="https://img.shields.io/github/go-mod/go-version/hey-arofia/drafty?style=for-the-badge" alt="Go version"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/hey-arofia/drafty?style=for-the-badge" alt="License"></a>
  <a href="https://github.com/hey-arofia/drafty/releases"><img src="https://img.shields.io/github/downloads/hey-arofia/drafty/total?style=for-the-badge" alt="Total downloads"></a>
</p>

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
go build -o drafty .
```

On Windows, the output executable is `drafty.exe`.

Move the executable to a directory in your system `PATH` to invoke it from other directories.

To build all supported platform archives and a `checksums.txt` file:

```powershell
.\build.ps1
```

### Prebuilt Archives

The distribution directory contains platform-specific archives (found in releases):

- Windows (x64): `drafty-windows-amd64.zip`
- macOS (Apple Silicon): `drafty-macos-arm64.tar.gz`
- macOS (Intel): `drafty-macos-amd64.tar.gz`
- Linux (x64): `drafty-linux-amd64.tar.gz`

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