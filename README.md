# coreutils.ai

The MCP filesystem server that makes agents actually useful.

Agent-native filesystem and text utilities exposed through individual MCP (Model Context Protocol) tools over stdio.

## Purpose

`coreutils.ai` is a small Go implementation of coreutils-style utilities designed for agents, not interactive shells. Each capability is an individual MCP tool with typed arguments, structured JSON output, and machine-readable error codes. Filesystem access is confined to an explicitly configured workspace using `os.Root`.

This is **not** GNU Coreutils, is not affiliated with the GNU project, and does not aim for complete GNU Coreutils compatibility.

## Current tools

- `ls` — list directory entries (bounded, recursive, sorted, filtered, truncated). Hidden (dot-prefixed) directories are not traversed and hidden entries are omitted unless `all=true`.
- `cat` — read a regular file with line/byte/scan accounting (UTF-8 only). Directories, FIFOs, devices, sockets, and other non-regular objects are rejected.

More tools (grep, find, head, tail, wc, sort, uniq, sed, xargs, diff) are planned but not implemented.

## MCP architecture

- Server name: `coreutils.ai`, version injected at build time (`0.1.0`).
- Transport: MCP stdio. Stdout is reserved for protocol messages; all diagnostics and logs go to stderr via `slog`.
- Tools use typed handlers generated/validated by the official Go MCP SDK (`github.com/modelcontextprotocol/go-sdk v1.9.0`).
- Unknown arguments are strictly rejected (JSON Schema `additionalProperties: false`).
- One `os.Root` workspace handle is opened once and injected into both tools; it is never reopened per operation.
- Clean shutdown via context cancellation and `SIGINT`.

## Repository layout

```
cmd/coreutils-ai/main.go     process entry point (loads config, runs app)
internal/app/app.go          application lifecycle
internal/config/config.go    COREUTILS_WORKSPACE configuration
internal/fsroot/             workspace-confined filesystem root (os.Root)
internal/tools/ls/           ls tool (schema, handler, operation)
internal/tools/cat/          cat tool (schema, handler, operation)
internal/mcpserver/          MCP server + tool registration
internal/errors/             coded errors
internal/version/            build-injected version
integration/                 deterministic + FableCut integration tests
npm/                         CommonJS launcher + native platform packages
scripts/build-platforms.mjs  six-target release build
```

## Input / output schemas

### `ls`

Input (all optional unless noted):

| field | type | default | hard max |
|---|---|---|---|
| path | string | `.` | — |
| all | bool | false | — |
| long | bool | false | — |
| recursive | bool | false | — |
| sort | "name\|size\|modified" | "name" | — |
| reverse | bool | false | — |
| directories_only | bool | false | — |
| files_only | bool | false | — |
| max_entries | int | 500 | 5,000 |
| max_depth | int | 16 | 64 |
| max_output_bytes | int | 65,536 | 1,048,576 |

`directories_only` and `files_only` are mutually exclusive.

Output: `path`, `entries[]` (name, path, type, size?, modified?), `total_entries_returned`, `entries_inspected`, `truncated`, `truncation_reason`.

Sorting is applied per directory (each directory's entries are sorted independently as recursion descends), not globally across the whole tree. Modified-time and size sorting use the entry name as a deterministic tie-breaker. Reverse sorting is the exact reverse of the forward sort.

`max_output_bytes` bounds the structured/text content payload — i.e. the serialized tool output emitted as both `structuredContent` and JSON `content`. It does not bound the entire wire protocol envelope (JSON-RPC framing, IDs, method, params, etc.). Mandatory response metadata (`path`, `total_entries_returned`, `entries_inspected`, `truncated`, `truncation_reason`) is preserved even when output is truncated; if the metadata itself cannot fit, the call fails with `INVALID_INPUT`.

### `cat`

Input:

| field | type | default | hard max |
|---|---|---|---|
| path | string | **required** | — |
| number_lines | bool | false | — |
| start_line | int | 1 | — |
| max_lines | int | 500 | 5,000 |
| max_bytes | int | 65,536 | 1,048,576 |
| max_scan_bytes | int | 8,388,608 | 67,108,864 |
| encoding | string | "utf-8" | — |

Only UTF-8 is supported.

Output: `path`, `content`, `start_line`, `end_line`, `lines_returned`, `bytes_returned`, `file_size`, `truncated`, `truncation_reason`, `next_start_line`.

## Error codes

Errors carry stable, machine-readable external string identifiers. Internally
they are represented with a typed `Code` enum (`internal/errors`), converted to
the external strings below at a single centralized boundary:

`INVALID_INPUT`, `NOT_FOUND`, `NOT_FILE`, `PERMISSION_DENIED`, `PATH_OUTSIDE_WORKSPACE`, `BINARY_FILE`, `MALFORMED_ENCODING`, `SCAN_LIMIT`, `IO_ERROR`.

Failed reads are never silently converted into successful empty output. Unexpected internal errors are normalized and reported as tool errors rather than silent empty results.

## Resource limits

- `ls`: global entry budget (`max_entries`, hard 5,000), recursion depth (`max_depth`, hard 64), output byte budget (`max_output_bytes`, hard 1,048,576) measured on the structured/text content payload (not the full wire envelope), bounded batch directory iteration, no symlink-following recursion.
- `cat`: regular files only; FIFO/device/socket rejection before opening so reads cannot block; line budget (`max_lines`, hard 5,000), byte budget (`max_bytes`, hard 1,048,576), scan budget (`max_scan_bytes`, hard 67,108,864), UTF-8 only.
- Mandatory response metadata is preserved under truncation; if the metadata itself cannot fit within `max_output_bytes`, the call fails with `INVALID_INPUT`.

## Installation

```bash
npx coreutils.ai
npm install -g coreutils.ai
coreutils.ai
```

The Go executable is the product; npm is only the delivery layer. A small CommonJS launcher detects the platform, resolves the native executable, spawns it with inherited stdio/stdout/stderr, forwards arguments, and propagates exit status/signals. No MCP or utility logic lives in JavaScript; there are no postinstall or runtime network downloads.

The main package's `optionalDependencies` use local `file:` references to the six platform packages. These are development scaffolding for local installs only; a registry release would replace them with published platform-package versions. The launcher also falls back to the local source-tree `npm/platforms/<platform>/` layout during development.

## Supported platforms (native binaries)

| npm package | Go target |
|---|---|
| coreutils.ai-win32-x64 | windows/amd64 (.exe) |
| coreutils.ai-win32-arm64 | windows/arm64 (.exe) |
| coreutils.ai-linux-x64 | linux/amd64 |
| coreutils.ai-linux-arm64 | linux/arm64 |
| coreutils.ai-darwin-x64 | darwin/amd64 |
| coreutils.ai-darwin-arm64 | darwin/arm64 |

Builds use `CGO_ENABLED=0`, `-trimpath`, `-buildvcs=false`, and linker-injected version metadata.

## Build

Requires Go 1.26.5.

```bash
go build ./cmd/coreutils-ai
node scripts/build-platforms.mjs   # six release targets
```

## Tests

```bash
gofmt -w .
go vet ./...
go test ./...
go build ./cmd/coreutils-ai
```

The `-race` detector is not available on this Windows/LLVM toolchain (no C compiler).

### FableCut integration

The locally cloned `ronak-create/FableCut` repository is used as a real-world read-only workspace. It is never copied into or modified by this project.

```bash
FABLECUT_PATH=/path/to/FableCut go test ./integration/ -run TestFableCutIntegration -v
```

When `FABLECUT_PATH` is unset, the FableCut test skips and CI does not depend on it.

## Workspace confinement

All filesystem operations go through `os.Root`, which confines operations to the opened directory tree (including symlink resolutions that would escape). It is **not** a full OS sandbox: mount traversals, bind mounts, `/proc`, and device files are not prohibited. See `docs/security.md`.

## Known limitations

- Only `ls` and `cat` are implemented.
- Only UTF-8 encoding in `cat`.
- Line-level continuation only for `cat` (no byte-offset continuation).
- `os.Root` is not a complete OS sandbox.
- The npm platform packages are not published from CI.

## License

MIT
