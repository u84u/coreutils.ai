# Security

## Threat model

`coreutils.ai` is an agent-facing MCP server. Agents invoke individual tools with typed arguments. The server must never read or write outside the configured workspace, must never execute arbitrary shell commands, and must bound resource usage so a single call cannot exhaust memory or disk.

## Workspace confinement

All filesystem access passes through `os.Root` handles held by the root registry (`internal/roots`). One root is opened at startup for each path in `COREUTILS_WORKSPACE`; those startup roots are protected and cannot be removed. `workspace_add` can add more roots at runtime, and `workspace_remove` can remove them. Each root has a stable ID (`root-1`, `root-2`, ...), and every tool call resolves its `root_id` through the registry.

`workspace_add` rejects a path that is not absolute, that is a drive or filesystem root, that is the home directory, or that duplicates an active root.

Tool arguments are workspace-relative POSIX paths and are validated by `fsroot.ValidatePath` before use:

- empty paths and NUL bytes are rejected,
- absolute paths and volume-qualified (drive/UNC) paths are rejected,
- `..` traversal is rejected,
- malformed paths and empty segments are rejected,
- Windows separators are normalized to POSIX forward slashes,
- Unicode filenames are preserved.

Untrusted arguments are never passed to `os.Open` or `os.ReadFile` directly.

A removed root is unlinked at once, so no new call can use it. Its handle closes when the last in-flight request on that root releases it. This keeps running requests correct and does not leak the handle.

## os.Root guarantees and limitations

`os.Root` confines operations to the opened directory tree, including symlink resolutions that would otherwise escape the root. In-tree symlinks work; out-of-root symlinks cannot be opened through the handle. This is tested for both cases in `internal/fsroot/root_test.go`.

However, `os.Root` is **not a complete OS sandbox**. It does not prohibit every mount traversal, Linux bind mounts, `/proc` special files, or access to Unix device files. Do not treat `coreutils.ai` as a sandbox for untrusted agents that can influence the host beyond the MCP tools.

## No shell execution

The server never invokes a shell. All operations are direct Go standard-library filesystem calls. There is no custom JSON-RPC implementation; the official Go MCP SDK handles the protocol.

Regular files only for content tools: `cat` and `grep` check the file type before reading. Directories, FIFOs, devices, and sockets are rejected, so a read cannot block on a FIFO. The shared walker labels such entries `special`, and recursive `grep` skips them.

## Error codes

Errors carry stable, machine-readable codes: `INVALID_INPUT`, `NOT_FOUND`, `NOT_FILE`, `PERMISSION_DENIED`, `PATH_OUTSIDE_WORKSPACE`, `SYMLINK_NOT_ALLOWED`, `SYMLINK_LOOP`, `BINARY_FILE`, `MALFORMED_ENCODING`, `SCAN_LIMIT`, `RESOURCE_LIMIT`, `UNSUPPORTED_FILE_TYPE`, `IO_ERROR`. Failed reads are never silently converted into successful empty content.

## Resource limits

- `ls`: global entry budget (`max_entries`, hard 5,000), recursion depth (`max_depth`, hard 64), output byte budget (`max_output_bytes`, hard 1,048,576) measured on the structured/text content payload (not the full wire envelope), bounded batch directory iteration, no symlink-following recursion.
- `cat`: regular files only; line budget (`max_lines`, hard 5,000), byte budget (`max_bytes`, hard 1,048,576), scan budget (`max_scan_bytes`, hard 67,108,864), UTF-8 only. FIFO reads cannot block because the file type is validated before opening.
- `grep`: match budget (`max_matches`, hard 10,000), output byte budget (`max_output_bytes`, hard 1,048,576) counted on the exact serialized matches, per-line scan budget (65,536 bytes), streaming line reads, no whole-file reads, context cancellation between files and lines. A stated `max_output_bytes` too small for the response metadata is rejected with `INVALID_INPUT` instead of returning an oversized result.
- `stat`: metadata only, no content reads, so it cannot block on a FIFO or device. It uses `Lstat` first and follows a symlink only with `follow_symlink=true`. A symlink target is printed root-relative only when it resolves inside the workspace; an absolute or escaping target is never printed, and following it returns `SYMLINK_NOT_ALLOWED`.
- `find`: entry budget (`max_entries`, hard 5,000), depth budget (`max_depth`, hard 64), output byte budget (`max_output_bytes`, hard 1,048,576). It reads directory entries and metadata only, never file content. Hidden entries are filtered before descent, `exclude` stops descent into matching directories, and symlinks are listed but never followed, so it cannot escape the root or block on a FIFO or device. Truncation is explicit and zero matches is a successful empty result.
- `diff`: compares two regular files only, each capped at 8 MiB (`RESOURCE_LIMIT`), with a 1,000,000 comparison-cell cap that returns `complexity_limit` instead of slow quadratic work. Binary files are summarised without content, and the output byte budget (`max_output_bytes`, hard 1,048,576) bounds the hunks. It never shells out.
- `tree`: depth budget (`max_depth`, hard 64), entry budget (`max_entries`, hard 5,000), output byte budget (`max_output_bytes`, hard 1,048,576). It reads directory entries and metadata only, filters hidden entries before descent, stops descent into excluded directories, and never follows symlinks.
- `wc`: streaming scan of regular files only in 64 KiB chunks with a scan budget (`max_scan_bytes`, hard 67,108,864); counts stop at the limit and are marked incomplete. The byte count uses metadata and needs no read.
- `tail`: reverse block read of regular files only with bounded memory and an 8 MiB scan cap, line budget (`lines`, hard 5,000) and output byte budget (`max_bytes`, hard 1,048,576). Binary and malformed UTF-8 content is rejected instead of being returned.
- `head`: streaming read of regular files only, line budget (`lines`, hard 5,000) and output byte budget (`max_bytes`, hard 1,048,576), binary rejection from the first 8,192 bytes. A FIFO or device is rejected before opening, so the call cannot block.
- `file`: one bounded sample per call (`sample_bytes`, default 8,192, hard 65,536), so it never loads a whole file. Non-regular entries are identified from metadata and never opened, so a FIFO or device cannot block the call. Format detection is limited to a short magic-number list and makes no content claims beyond it.

## Known limitations

- Implemented tools: `ls`, `cat`, `head`, `tail`, `wc`, `tree`, `diff`, `grep`, `stat`, `find`, `file`, `workspace_list`, `workspace_add`, `workspace_remove`.
- Only UTF-8 is supported by `cat`.
- `os.Root` is not a full OS sandbox (see above).
- Continuation in `cat` is line-level only; no byte-offset continuation.
- `grep` binary detection reads the first 8,192 bytes of a file. A NUL byte after that point is not detected, so such a file is treated as text.
