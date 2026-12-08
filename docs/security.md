# Security

## Threat model

`coreutils.ai` is an agent-facing MCP server. Agents invoke individual tools with typed arguments. The server must never read or write outside the configured workspace, must never execute arbitrary shell commands, and must bound resource usage so a single call cannot exhaust memory or disk.

## Workspace confinement

All filesystem access passes through a single `os.Root` handle opened once at startup over the configured workspace (`COREUTILS_WORKSPACE`). Tool arguments are workspace-relative POSIX paths and are validated by `fsroot.ValidatePath` before use:

- empty paths and NUL bytes are rejected,
- absolute paths and volume-qualified (drive/UNC) paths are rejected,
- `..` traversal is rejected,
- malformed paths and empty segments are rejected,
- Windows separators are normalized to POSIX forward slashes,
- Unicode filenames are preserved.

Untrusted arguments are never passed to `os.Open` or `os.ReadFile` directly.

## os.Root guarantees and limitations

`os.Root` confines operations to the opened directory tree, including symlink resolutions that would otherwise escape the root. In-tree symlinks work; out-of-root symlinks cannot be opened through the handle. This is tested for both cases in `internal/fsroot/root_test.go`.

However, `os.Root` is **not a complete OS sandbox**. It does not prohibit every mount traversal, Linux bind mounts, `/proc` special files, or access to Unix device files. Do not treat `coreutils.ai` as a sandbox for untrusted agents that can influence the host beyond the MCP tools.

## No shell execution

The server never invokes a shell. All operations are direct Go standard-library
filesystem calls. `cat` operates on regular files only: the file type is
validated via `Stat` before the file is opened or scanned, so directories,
FIFOs, devices, and sockets are rejected without ever blocking on a read. There
is no custom JSON-RPC implementation; the official Go MCP SDK handles the protocol.

## Error codes

Errors carry stable, machine-readable codes: `INVALID_INPUT`, `NOT_FOUND`, `NOT_FILE`, `PERMISSION_DENIED`, `PATH_OUTSIDE_WORKSPACE`, `BINARY_FILE`, `MALFORMED_ENCODING`, `SCAN_LIMIT`, `IO_ERROR`. Failed reads are never silently converted into successful empty content.

## Resource limits

- `ls`: global entry budget (`max_entries`, hard 5,000), recursion depth (`max_depth`, hard 64), output byte budget (`max_output_bytes`, hard 1,048,576) measured on the structured/text content payload (not the full wire envelope), bounded batch directory iteration, no symlink-following recursion.
- `cat`: regular files only; line budget (`max_lines`, hard 5,000), byte budget (`max_bytes`, hard 1,048,576), scan budget (`max_scan_bytes`, hard 67,108,864), UTF-8 only. FIFO reads cannot block because the file type is validated before opening.

## Known limitations

- Only `ls` and `cat` are implemented.
- Only UTF-8 is supported by `cat`.
- `os.Root` is not a full OS sandbox (see above).
- Continuation in `cat` is line-level only; no byte-offset continuation.
