# Write tools security review

Status: review only. No write tool is implemented yet. All P0 and P1 tools
(`ls`, `cat`, `head`, `tail`, `wc`, `tree`, `diff`, `grep`, `stat`, `find`,
`file`) are read-only and complete.

`MEGA_GOAL.md` says the write and mutation tools are P2 and start "only after
security review". This document is that review. It lists what must change
before the first write tool ships.

## 1. Current state

- `internal/fsroot/root.go` exposes `Open`, `OpenDir`, `Stat`, `Lstat`,
  `Readlink` and `ReadDir` only. It has no method that creates, changes,
  renames or removes an entry.
- Every tool input goes through `fsroot.ValidatePath` and then `os.Root`, which
  confines symlink resolution to the opened tree.
- The workspace registry can add and remove roots at runtime, and removed roots
  close when their last user releases them.

So the write tools need new, deliberately small `fsroot` methods. Adding a
general "do anything" method would defeat the confinement that the read tools
rely on.

## 2. New fsroot methods and their rules

Each method takes a `ValidatePath`-checked path and holds the root mutex.

| method | rule |
|---|---|
| `Create(name)` | `O_CREATE\|O_EXCL\|O_WRONLY`; never replace an existing entry |
| `OpenFile(name, flag, perm)` | only the fixed flag sets the tools need; no raw caller flags |
| `Mkdir(name, perm)` | fails if the path exists; `MkdirAll` only behind `parents=true` |
| `Remove(name)` | removes one entry; never removes the root itself |
| `Rename(old, new)` | both paths validated; same root only |

Additional rules for all of them:

- Reject `.` and an empty path.
- Reject a path whose parent is a symlink that leaves the root; `os.Root`
  already does this, and a test must prove it.
- Never open a FIFO, device or socket for writing: check `Lstat` first.
- Report no absolute paths in results or errors.

## 3. Per-tool controls

### `write` (P2)

- Modes `create` and `replace`. `create` must fail if the file exists.
- `replace` requires the caller to pass the current content hash. A mismatch
  is a conflict error, not an overwrite. This stops an agent from clobbering a
  file that changed after it read it.
- Hard maximum content size (for example 1 MiB).
- Write to a temporary file in the same directory, then rename, where the
  platform allows it. Document that Windows rename over an existing file is
  limited.
- Result reports bytes written and the new hash, never the content.

### `edit` (P2)

- Operations `replace_once`, `replace_all`, `insert_before`, `insert_after`.
- Exact text matching only, no implicit regex.
- `replace_once` fails unless there is exactly one match. `replace_all`
  returns the match count.
- Same expected-hash check and atomic write as `write`.
- Reject a new size over the same hard maximum.

### `mkdir` (P2)

- `parents=false` by default.
- Fail if the path exists and is not a directory.
- Result reports the created path, root-relative.

### `move` (P2)

- `overwrite=false` by default.
- Same root only. Cross-root moves are refused: copy plus delete is not atomic.
- Refuse to move a directory into itself.

### `copy` (P2)

- Regular files first. Recursive directory copy can come later.
- Never copy a symlink as a symlink without an explicit, safe policy.
- `overwrite=false` by default, with bounded entries and bytes.

### `delete` (P2)

- Non-recursive by default. `recursive=true` needs `max_entries`.
- Never delete a workspace root or a path that resolves to it.
- Never follow symlinks during a recursive delete.
- Return partial failures without absolute paths.

## 4. Approval policy

The plan calls these tools "approval-gated". The MCP server cannot prompt a
user by itself, so approval has to come from the client. Options:

1. Client-side: the tool description tells the client that these tools need
   confirmation. Simple, but enforced only by the client.
2. Server-side gate: an environment variable (for example
   `COREUTILS_ALLOW_WRITES=1`) enables the write tools; without it they are
   not registered at all. This gives a hard default-off.

Recommendation: both. Register write tools only when the variable is set, and
state in each description that the client must confirm the call.

## 5. Tests required before the first write tool ships

- Confinement: escape via `..`, absolute path, symlinked parent, and a symlink
  that points outside the root.
- Collision: create over an existing file, replace with a stale hash.
- Symlink: write through a symlink inside the root, and refuse one that leaves.
- Permissions and read-only files.
- Atomicity: a failed write leaves the original intact; no temporary file is
  left behind.
- Limits: content over the hard maximum is rejected before any write.
- Registry: a removed root cannot be written to.

## 6. Decisions needed

1. Do write tools stay off unless `COREUTILS_ALLOW_WRITES=1` is set?
2. Is a current-content hash required for every replace and edit?
3. Do we start with `write` and `mkdir` only, and add `edit`, `move`,
   `copy`, `delete` after real use?

Until these are answered, the write tools stay unimplemented.
