# coreutils.ai

The MCP filesystem server that makes agents actually useful.

Agent-native filesystem and text utilities exposed through individual MCP (Model Context Protocol) tools over stdio.

## Purpose

`coreutils.ai` is a small Go implementation of coreutils-style utilities designed for agents, not interactive shells. Each capability is an individual MCP tool with typed arguments, structured JSON output, and machine-readable error codes. Filesystem access is confined to an explicitly configured workspace using `os.Root`.

This is **not** GNU Coreutils, is not affiliated with the GNU project, and does not aim for complete GNU Coreutils compatibility.

## Current tools

- `ls` — list directory entries (bounded, recursive, sorted, filtered, truncated). Hidden (dot-prefixed) directories are not traversed and hidden entries are omitted unless `all=true`.
- `cat` — read a regular file with line/byte/scan accounting (UTF-8 only). Directories, FIFOs, devices, sockets, and other non-regular objects are rejected.
- `head` — return the first lines of a regular text file, bounded by line and byte limits. Binary files are rejected.
- `tail` — return the last lines of a regular text file. It reads backwards with bounded memory and rejects binary files.
- `wc` — count lines, words, bytes, and optionally runes in a regular file. Counts are marked incomplete at the scan limit.
- `tree` — list a directory hierarchy as structured entries with path, name, type, and depth. Recursion, entry count, and output size are bounded.
- `diff` — compare two regular files and return line changes in hunks. Binary files get a concise summary; large inputs return an explicit limit.
- `grep` — search for a literal or regex pattern in files, line by line, with match context (path, line number, text). Binary files are skipped. Supports include/exclude globs, max matches, and max output bytes truncation.
- `stat` — report metadata for one path: type, size (regular files only), UTC modification time, permissions, and safe symlink details. It never reads file content.
- `find` — find files and directories by name glob, path pattern, type, or extension. It traverses recursively up to `max_depth` and returns metadata only; symlinks are listed but never followed.
- `file` — classify one entry as `text`, `binary`, `unknown`, or `special` from a bounded sample. It reads only `sample_bytes` bytes and reports a format only for a few known magic numbers.

## MCP architecture

- Server name: `coreutils.ai`, version injected at build time (`0.1.0`).
- Transport: MCP stdio. Stdout is reserved for protocol messages; all diagnostics and logs go to stderr via `slog`.
- Tools use typed handlers generated/validated by the official Go MCP SDK (`github.com/modelcontextprotocol/go-sdk v1.9.0`).
- Unknown arguments are strictly rejected (JSON Schema `additionalProperties: false`).
- Workspace roots are opened once at startup from `COREUTILS_WORKSPACE` (an OS-native path list) and held in a concurrency-safe root registry. Each root has a stable session ID (`root-1`, `root-2`, ...). Startup roots are protected and cannot be removed at runtime.
- Tools accept an optional `root_id` argument to select a workspace root. When omitted and exactly one root is configured, that root is used; when multiple roots are configured, `root_id` is required.
- Clean shutdown via context cancellation and `SIGINT`.

## Repository layout

```
cmd/coreutils-ai/main.go     process entry point (loads config, runs app)
internal/app/app.go          application lifecycle
internal/config/config.go    COREUTILS_WORKSPACE configuration
internal/errors/             coded errors
internal/fsroot/             workspace-confined filesystem root (os.Root)
internal/mcpserver/          MCP server + tool registration
internal/roots/              multi-root workspace registry
internal/tools/cat/          cat tool (schema, handler, operation)
internal/tools/diff/         diff tool (schema, handler, operation)
internal/tools/file/         file tool (schema, handler, operation)
internal/tools/find/         find tool (schema, handler, operation)
internal/tools/grep/         grep tool (schema, handler, operation)
internal/tools/head/         head tool (schema, handler, operation)
internal/tools/ls/           ls tool (schema, handler, operation)
internal/tools/stat/         stat tool (schema, handler, operation)
internal/tools/tail/         tail tool (schema, handler, operation)
internal/tools/tree/         tree tool (schema, handler, operation)
internal/tools/wc/           wc tool (schema, handler, operation)
internal/traversal/          shared traversal walker + line reader
internal/version/            build-injected version
integration/                 MCP protocol integration tests
```

## Input / output schemas

### `ls`

Input (all optional unless noted):

| field | type | default | hard max |
|---|---|---|---|
| root_id | string | — | — |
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

`root_id` selects the workspace root when multiple are configured. `directories_only` and `files_only` are mutually exclusive.

Output: `path`, `entries[]` (name, path, type, size?, modified?), `total_entries_returned`, `entries_inspected`, `truncated`, `truncation_reason`.

Sorting is applied per directory (each directory's entries are sorted independently as recursion descends), not globally across the whole tree. Modified-time and size sorting use the entry name as a deterministic tie-breaker. Reverse sorting is the exact reverse of the forward sort. Size and modified sorting work without `long`; the `size` and `modified` fields appear only when `long=true`.

`max_entries` bounds the returned entries. Entries removed by `all`, `files_only`, or `directories_only` do not count against it, so hidden files cannot starve the visible result set. A directory at `max_depth` sets `truncated` only when it holds at least one entry that would have been listed.

`max_output_bytes` bounds the structured/text content payload — i.e. the serialized tool output emitted as both `structuredContent` and JSON `content`. It does not bound the entire wire protocol envelope (JSON-RPC framing, IDs, method, params, etc.). Mandatory response metadata (`path`, `total_entries_returned`, `entries_inspected`, `truncated`, `truncation_reason`) is preserved even when output is truncated; if the metadata itself cannot fit, the call fails with `INVALID_INPUT`.

### `cat`

Input:

| field | type | default | hard max |
|---|---|---|---|
| root_id | string | — | — |
| path | string | **required** | — |
| number_lines | bool | false | — |
| start_line | int | 1 | — |
| max_lines | int | 500 | 5,000 |
| max_bytes | int | 65,536 | 1,048,576 |
| max_scan_bytes | int | 8,388,608 | 67,108,864 |
| encoding | string | "utf-8" | — |

Only UTF-8 is supported.

Output: `path`, `content`, `start_line`, `end_line`, `lines_returned`, `bytes_returned`, `file_size`, `truncated`, `truncation_reason`, `next_start_line`.

### `grep`

Input (all optional unless noted):

| field | type | default | hard max |
|---|---|---|---|
| root_id | string | — | — |
| pattern | string | **required** | — |
| path | string | `.` | — |
| fixed_string | bool | false | — |
| case_insensitive | bool | false | — |
| recursive | bool | false | — |
| all | bool | false | — |
| include | string[] | — | — |
| exclude | string[] | — | — |
| max_matches | int | 10,000 | 10,000 |
| max_output_bytes | int | 1,048,576 | 1,048,576 |

Output: `path`, `matches[]` (path, line, text), `total_matches`, `files_searched`, `truncated`, `truncation_reason`.

### `stat`

Input:

| field | type | default |
|---|---|---|
| root_id | string | — |
| path | string | **required** |
| follow_symlink | bool | false |

Output: `path`, `type` (`file|directory|symlink|other`), `size?`, `modified` (UTC RFC3339), `mode` (octal permissions), `followed_symlink?`, `symlink_target?`, `symlink_target_outside_workspace?`.

`stat` uses `Lstat` first, so a symlink is reported as `symlink` unless `follow_symlink=true`. `size` is reported only for regular files. A symlink target is printed root-relative only when it stays inside the workspace; an absolute or escaping target is never printed, and following it fails with `SYMLINK_NOT_ALLOWED`.

### `find`

Input (all optional):

| field | type | default | hard max |
|---|---|---|---|
| root_id | string | — | — |
| path | string | `.` | — |
| name | string glob | — | — |
| path_pattern | string glob | — | — |
| type | "any\|file\|directory\|symlink" | "any" | — |
| extension | string | — | — |
| all | bool | false | — |
| include | string[] | — | — |
| exclude | string[] | — | — |
| max_depth | int | 16 | 64 |
| max_entries | int | 500 | 5,000 |
| max_output_bytes | int | 65,536 | 1,048,576 |

Output: `path`, `entries[]` (path, type, size?, modified), `total_entries_returned`, `entries_inspected`, `truncated`, `truncation_reason`.

`find` always traverses recursively; `max_depth` bounds the descent. `name` matches the base name, `path_pattern` matches the root-relative path (or the base name if it has no `/`), and `extension` accepts `go` or `.go`. Hidden entries are skipped and not traversed unless `all=true`. `exclude` also stops descent into a matching directory. Zero matches is a successful empty result. A `path` that is a file is matched as a single entry. Symlinks are reported as `symlink` and are never followed or descended into.

### `head`

Input:

| field | type | default | hard max |
|---|---|---|---|
| root_id | string | — | — |
| path | string | — (required) | — |
| lines | int | 10 | 5,000 |
| max_bytes | int | 65,536 | 1,048,576 |

Output: `path`, `content`, `lines_returned`, `bytes_returned`, `file_size`, `truncated`, `truncation_reason?` (`max_lines` or `max_bytes`).

`head` streams the file and returns the first `lines` lines with their original terminators, so CRLF and a missing final newline are preserved. A binary file (a NUL byte in the first 8,192 bytes) is rejected with `BINARY_FILE`. A line that does not fit in `max_bytes` is not partially returned; the call stops before it with `truncation_reason: max_bytes`.

### `tail`

Input:

| field | type | default | hard max |
|---|---|---|---|
| root_id | string | — | — |
| path | string | — (required) | — |
| lines | int | 10 | 5,000 |
| max_bytes | int | 65,536 | 1,048,576 |

Output: `path`, `content`, `lines_returned`, `bytes_returned`, `file_size`, `truncated`, `truncation_reason?` (`max_lines`, `max_bytes`, or `scan_limit`).

`tail` reads the file backwards in 32 KiB blocks, so memory stays bounded. It stops at the start of the file, after `lines` lines, or after 8 MiB of scanned bytes (`scan_limit`). A trailing newline does not create an empty last line. Complete lines are returned with their original terminators, so CRLF is preserved. Content that contains a NUL byte fails with `BINARY_FILE`, and content that is not valid UTF-8 fails with `MALFORMED_ENCODING`.

### `wc`

Input:

| field | type | default | hard max |
|---|---|---|---|
| root_id | string | — | — |
| path | string | — (required) | — |
| lines | bool | true when no count is set | — |
| words | bool | true when no count is set | — |
| bytes | bool | true when no count is set | — |
| runes | bool | false | — |
| max_scan_bytes | int | 8,388,608 | 67,108,864 |

Output: `path`, `lines?`, `words?`, `bytes`, `runes?`, `file_size`, `scanned_bytes`, `scan_complete`, `truncation_reason?` (`scan_limit`).

`lines` counts LF bytes, so a file without a final newline has one fewer line than it has text lines. `words` counts runs of non-whitespace runes, with whitespace decided by Unicode. `bytes` is the file size from metadata and needs no read. `runes` counts UTF-8 sequences and counts each invalid byte as one rune. When `max_scan_bytes` is reached, the counts cover the scanned prefix and `scan_complete` is false.

### `tree`

Input (all optional):

| field | type | default | hard max |
|---|---|---|---|
| root_id | string | — | — |
| path | string | `.` | — |
| max_depth | int | 16 | 64 |
| all | bool | false | — |
| include | string[] | — | — |
| exclude | string[] | — | — |
| max_entries | int | 500 | 5,000 |
| max_output_bytes | int | 65,536 | 1,048,576 |
| directories_only | bool | false | — |

Output: `path`, `entries[]` (path, name, type, depth), `total_entries_returned`, `entries_inspected`, `directory_count`, `file_count`, `truncated`, `truncation_reason?` (`max_depth`, `max_entries`, or `output_bytes`).

`depth` is relative to the start path: direct children are depth 1. Hidden entries are skipped and not traversed unless `all=true`. `exclude` also stops descent into a matching directory. Entries are listed in name-sorted depth-first order. Symlinks are listed as `symlink` and never followed. `directory_count` and `file_count` cover the returned entries only. A `path` that is not a directory is rejected with `INVALID_INPUT`.

### `diff`

Input:

| field | type | default | hard max |
|---|---|---|---|
| root_id | string | — | — |
| path_a | string | — (required) | — |
| path_b | string | — (required) | — |
| mode | "auto\|text\|binary" | "auto" | — |
| context | int | 3 | 20 |
| max_output_bytes | int | 65,536 | 1,048,576 |

Output: `path_a`, `path_b`, `mode`, `identical`, `file_size_a`, `file_size_b`, `lines_added`, `lines_removed`, `hunks[]` (`old_start`, `old_lines`, `new_start`, `new_lines`, `lines`), `hunk_count`, `truncated`, `truncation_reason?` (`max_output_bytes` or `complexity_limit`).

Hunk lines start with a space (context), `-` (only in `path_a`), or `+` (only in `path_b`). This is a simple line diff, not a GNU unified diff. Lines are compared byte-exact except that the LF separator is not part of the line, so a trailing newline alone does not count as a difference, and a CRLF file differs from an LF file on every line. `mode: auto` uses the binary summary when either file has a NUL byte in its first 8,192 bytes; `binary` always summarises and never returns content. Each file is capped at 8 MiB (`RESOURCE_LIMIT`), and a line diff that would need more than 1,000,000 comparison cells returns `complexity_limit` without hunks.

### `file`

Input:

| field | type | default | hard max |
|---|---|---|---|
| root_id | string | — | — |
| path | string | — (required) | — |
| sample_bytes | int | 8,192 | 65,536 |
| detect_format | bool | false | — |

Output: `path`, `classification` (`text|binary|unknown|special`), `reason`, `sampled_bytes`, `sample_complete`, `file_size?` (regular files only), `special_type?` (`directory|device|socket|fifo|other`), `format?`, `mime_type?`.

`file` reads at most `sample_bytes` bytes and never loads the whole file. A NUL byte in the sample means `binary` (`reason: nul_byte`). Valid UTF-8 means `text` (`valid_utf8`), and an empty file is `text` (`empty`). Invalid UTF-8 with no NUL byte is `unknown` (`invalid_utf8`). A sample that cuts a multi-byte UTF-8 rune is trimmed before the check, so the limit alone does not change the result. When `sample_complete` is false, the classification covers only the sampled prefix. Directories, devices, sockets, and FIFOs are `special` and are never opened. Symlinks are followed, matching `cat`. `detect_format` adds `format`/`mime_type` only for a short magic-number list (png, jpeg, gif, pdf, zip, gzip, elf, mach-o, mp3, mp4).

## Error codes

Errors carry stable, machine-readable external string identifiers. Internally
they are represented with a typed `Code` enum (`internal/errors`), converted to
the external strings below at a single centralized boundary:

`INVALID_INPUT`, `NOT_FOUND`, `NOT_FILE`, `PERMISSION_DENIED`, `PATH_OUTSIDE_WORKSPACE`, `BINARY_FILE`, `MALFORMED_ENCODING`, `SCAN_LIMIT`, `IO_ERROR`.

Failed reads are never silently converted into successful empty output. Unexpected internal errors are normalized and reported as tool errors rather than silent empty results.

## Resource limits

- `ls`: global entry budget (`max_entries`, hard 5,000), recursion depth (`max_depth`, hard 64), output byte budget (`max_output_bytes`, hard 1,048,576) measured on the structured/text content payload (not the full wire envelope), bounded batch directory iteration, no symlink-following recursion.
- `cat`: regular files only; FIFO/device/socket rejection before opening so reads cannot block; line budget (`max_lines`, hard 5,000), byte budget (`max_bytes`, hard 1,048,576), scan budget (`max_scan_bytes`, hard 67,108,864), UTF-8 only.
- `find`: entry budget (`max_entries`, hard 5,000), depth budget (`max_depth`, hard 64), output byte budget (`max_output_bytes`, hard 1,048,576) counted on the exact serialized entries, deterministic name-sorted depth-first order, metadata only (no content reads, no symlink following).
- `file`: one bounded sample per call (`sample_bytes`, hard 65,536), non-regular entries rejected before opening, format detection limited to magic numbers.
- `head`: streaming read, line budget (`lines`, hard 5,000), output byte budget (`max_bytes`, hard 1,048,576), binary rejection from the first 8,192 bytes, regular files only.
- `tail`: reverse block read with bounded memory, 8 MiB scan cap, line budget (`lines`, hard 5,000), output byte budget (`max_bytes`, hard 1,048,576), regular files only.
- `wc`: streaming scan in 64 KiB chunks, scan budget (`max_scan_bytes`, hard 67,108,864), counts marked incomplete at the limit, byte count from metadata.
- `tree`: depth budget (`max_depth`, hard 64), entry budget (`max_entries`, hard 5,000), output byte budget (`max_output_bytes`, hard 1,048,576), name-sorted deterministic order, metadata only, no symlink following.
- `diff`: 8 MiB per file input cap, 1,000,000 LCS cell cap with an explicit `complexity_limit` result, context budget (`context`, hard 20), output byte budget (`max_output_bytes`, hard 1,048,576), binary files summarised without content.
- Mandatory response metadata is preserved under truncation; if the metadata itself cannot fit within `max_output_bytes`, the call fails with `INVALID_INPUT`.

## Installation

Build and run the native Go executable directly:

```bash
go build -o coreutils.ai ./cmd/coreutils-ai
COREUTILS_WORKSPACE=/path/to/workspace ./coreutils.ai
```

`COREUTILS_WORKSPACE` accepts an OS-native path list (semicolon on Windows, colon on Unix) for multiple workspace roots. A single path is also supported.

The executable speaks MCP over stdio: stdout carries only protocol messages, and all diagnostics go to stderr. Configure an MCP client to launch the built executable directly (using an absolute path), passing `COREUTILS_WORKSPACE` in the environment.

## Build

Requires Go 1.26.5.

```bash
go build ./cmd/coreutils-ai
```

Cross-compile for other platforms with `GOOS`/`GOARCH`, for example:

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false -o coreutils-ai ./cmd/coreutils-ai
```

## Tests

```bash
gofmt -w .
go vet ./...
go test ./...
go build ./cmd/coreutils-ai
```

The `-race` detector is not available on this Windows/LLVM toolchain (no C compiler).

## Workspace confinement

All filesystem operations go through `os.Root`, which confines operations to the opened directory tree (including symlink resolutions that would escape). It is **not** a full OS sandbox: mount traversals, bind mounts, `/proc`, and device files are not prohibited. See `docs/security.md`.

## Workspace management

Three additional MCP tools manage the root registry at runtime:

- `workspace_list` — list active roots with their session IDs, origin (`startup` or `runtime`), and protection status. Full absolute paths are hidden.
- `workspace_add` — add a runtime workspace root (absolute path + reason). Runtime roots are not persisted across sessions.
- `workspace_remove` — remove a runtime-added root by its session ID. Startup roots from `COREUTILS_WORKSPACE` are protected and cannot be removed.

## Known limitations

- Only `ls`, `cat`, `head`, `tail`, `wc`, `tree`, `diff`, `grep`, `stat`, `find`, and `file` are implemented.
- Only UTF-8 encoding in `cat` and `grep`.
- `os.Root` is not a complete OS sandbox.

## License

MIT
