This is the more accurate version:
# drafty

drafty is a lightweight, snapshot-based version control tool written in Go.

It tracks local files, stores file content by SHA-256 hash, and compares the working directory with JSON snapshot manifests. It does not provide staging areas, branches, or detached HEAD states.

## Features

- Creates snapshots directly from the working directory.
- Uses sequential snapshot IDs.
- Deduplicates file content under `.drafty/objects/`.
- Stores snapshot metadata and history as JSON.
- Detects added, modified, and deleted files.
- Displays text and binary file differences.
- Restores earlier snapshots.
- Creates an automatic safety snapshot before restoring dirty tracked files.
- Supports ignore patterns through `.drafty/.draftignore`.
- Builds native binaries for Windows, macOS, and Linux.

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

### Prebuilt Archives

The distribution directory contains platform-specific archives (found in releases):

- Windows (x64): `dist/drafty-windows-amd64.zip`
- macOS (Apple Silicon): `dist/drafty-macos-arm64.tar.gz`
- macOS (Intel): `dist/drafty-macos-amd64.tar.gz`
- Linux (x64): `dist/drafty-linux-amd64.tar.gz`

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

Check working-tree changes:

```bash
drafty status
```

View differences against the latest snapshot:

```bash
drafty diff
drafty diff main.go
```

View snapshot history:

```bash
drafty log
```

Restore a snapshot:

```bash
drafty go 1
```

When tracked files are dirty, `drafty go` creates a forced safety snapshot named `auto: before drafty go #<id>` before restoring the requested snapshot.

## Commands

| Command | Description |
| :--- | :--- |
| `drafty init` | Initialize `.drafty/` in the repository root. |
| `drafty snap -m "msg"` | Create a snapshot of tracked files. |
| `drafty snap -m "msg" --force` | Create a snapshot even when no tracked files changed. |
| `drafty status` | List added, modified, and deleted files relative to the latest snapshot. |
| `drafty diff [file]` | Compare the working tree with the latest snapshot, optionally for one file. |
| `drafty log` | Print snapshot history in reverse chronological order. |
| `drafty go <id>` | Restore a snapshot and save dirty tracked files in an automatic safety snapshot first. |
| `drafty undo` | Discard unsaved changes and restore the latest snapshot after confirmation. |
| `drafty undo -y` | Restore the latest snapshot without confirmation. |
| `drafty amend -m "msg"` | Replace the message of the latest snapshot. |
| `drafty drop <id>` | Remove a snapshot after confirmation. |
| `drafty drop <id> -y` | Remove a snapshot without confirmation. |
| `drafty gc` | Remove unreferenced object blobs. |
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

The current ignore parser ignores blank lines, lines beginning with `#`, and lines beginning with `!`. Directory patterns should end with `/`. Common examples include:

```text
.git/
*.exe
*.log
node_modules/
.DS_Store
Thumbs.db
```

Negated patterns beginning with `!` are not applied.

## License

MIT License. See [LICENSE](LICENSE) for details.
