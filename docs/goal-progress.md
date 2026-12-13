# Goal Progress Log

## Baseline (Phase 0) — complete

**Environment**
- OS/arch: windows/amd64
- Go version: go1.26.5
- coreutils.ai executable: `coreutils.ai.exe` (11,941,888 bytes), built 2026-12-08
- COREUTILS_WORKSPACE: not set
- Tests are self-contained: temporary workspaces are created in `t.TempDir()`; no external repository is required.

**Go checks (all pass)**
- `gofmt -l .` — clean
- `go vet ./...` — clean
- `go test -count=1 ./...` — all packages ok
- `go build ./...` — clean

**NPM/Node removal**
- Verified complete
- CI workflow preserves Go test matrix across ubuntu/windows/macOS

## Phase 1: Multi-root workspace model — complete

**Implemented**
- `internal/roots/registry.go` — concurrency-safe root registry with stable session IDs (`root-1`, `root-2`, ...), startup roots protected, `Close()` for all roots, `Resolve()` for tool root selection (empty ID → single root or INVALID_INPUT if multiple) with a use count: a removed root closes when its last in-flight use is released
- `internal/config/config.go` — `COREUTILS_WORKSPACE` parsed as OS-native path list (`os.PathListSeparator`), whitespace trimmed, empty entries skipped, duplicates deduplicated, at least one root required
- `internal/app/app.go` — opens all workspace roots into the registry, passes registry to MCP server
- `internal/mcpserver/server.go` — `New(registry, version)`, registers `ls`, `cat` with root resolver, registers `workspace_list`, `workspace_add`, `workspace_remove`, `Close()` method
- `internal/mcpserver/workspace.go` — `workspace_list` (lists roots with ID/origin/protection, hides absolute paths), `workspace_add` (adds runtime root with path+reason), `workspace_remove` (removes by ID, protects startup roots)
- `internal/tools/ls/` — `RootID` field on Input, handler uses `RootResolver`
- `internal/tools/cat/` — `RootID` field on Input, handler uses `RootResolver`
- Updated test helpers in `budget_test.go`, `server_test.go`, `integration/mcp_test.go` to use registry; updated tool count expectation (2→5→6)

**Tests** — all pass: `go test -count=1 ./...` all packages ok

## Phase 2: Shared primitives — complete

**Implemented**
- `internal/traversal/walker.go` — deterministic walker: start path, recursion, depth, hidden policy (exclusion before descent), include/exclude glob patterns, type filters (file/directory/symlink/any), max entries, context cancellation, deterministic name-sorted output within each directory. Uses `fsroot.Root` for confinement.
- `internal/traversal/walker_test.go` — 10 tests covering non-recursive, recursive, hidden exclude/include, max entries, type filters, include/exclude, deterministic order, context cancellation.
- `internal/traversal/reader.go` — bounded streaming line reader: LF/CRLF, final unterminated line, max line bytes (SCAN_LIMIT), context cancellation, works with data larger than internal buffer.
- `internal/traversal/reader_test.go` — 9 tests covering basic, CRLF, unterminated, empty, max line, exact max line, context cancellation, consecutive newlines, large buffer.

**Tests** — all pass: `go test -count=1 ./...` all packages ok

## Phase 2 tool: grep — complete (P0)

**Implemented**
- `internal/tools/grep/schema.go` — Input/Output schemas, Tool definition with JSON Schema
- `internal/tools/grep/operation.go` — grep operation: literal/regex/fixed-string matching, case-insensitive, recursive, hidden-file policy, include/exclude globs, max matches truncation, max output bytes truncation, binary file skipping (NUL byte detection), line-by-line streaming, context cancellation, root_id support
- `internal/tools/grep/handler.go` — handler using RootResolver
- `internal/tools/grep/operation_test.go` — 16 tests on self-contained temporary workspaces: literal, regex, literal metacharacters, case-insensitive, empty pattern, invalid regex, no match, recursive nested, non-recursive, hidden excluded/included, include/exclude globs, max matches, line numbers, binary skipped, multiple files

**Registered** — grep tool registered in MCP server as 6th tool (ls, cat, grep, workspace_list, workspace_add, workspace_remove)

**Tests** — all pass: `go test -count=1 ./...` all packages ok

## Phase 2 tool: stat — complete (P0)

**Implemented**
- `internal/tools/stat/schema.go` — Input/Output schemas, Tool definition; `path` is required
- `internal/tools/stat/operation.go` — `Lstat` first, `follow_symlink` opt-in, type/size/mtime/mode output, root-relative symlink target only when it stays inside the workspace, escaping target reported by flag only, `SYMLINK_NOT_ALLOWED` on follow
- `internal/tools/stat/handler.go` — handler using `RootResolver`
- `internal/fsroot/root.go` — new `Readlink` accessor on the confined root
- `internal/tools/stat/operation_test.go` — 13 tests: regular file, permissions, directory, missing, empty path, traversal and absolute path, no absolute path leak, symlink not followed/followed, nested relative target, outside target, broken link, cancellation
- `internal/tools/stat/fifo_unix_test.go` — FIFO identified from metadata as `other` without opening (Unix build tag)

**Registered** — stat is the 7th tool (ls, cat, grep, stat, workspace_list, workspace_add, workspace_remove); MCP discovery and a new `TestIntegrationStat` cover it. README and `docs/security.md` updated.

**Tests** — all pass: `gofmt -l .` clean, `go vet ./...`, `go test -count=1 ./...`, `go build ./cmd/coreutils-ai`, `GOOS=linux go vet ./...`.

## Phase 2 tool: find — complete (P0)

**Implemented**
- `internal/tools/find/schema.go` — Input/Output schemas, Tool definition; `type` enum, bounded `max_depth`/`max_entries`/`max_output_bytes`
- `internal/tools/find/operation.go` — name glob, path_pattern glob, type filter (any/file/directory/symlink), extension, hidden policy, include/exclude, bounded recursive traversal via the shared walker, metadata for matches only (size for regular files), explicit `max_entries`/`max_depth`/`output_bytes` truncation, empty result on zero matches
- `internal/tools/find/handler.go` — handler using `RootResolver`
- `internal/traversal/walker.go` — `WalkResult.DepthLimited`: `max_depth` counts as truncation only when the directory at the limit still has a visible child
- `internal/tools/find/operation_test.go` — 20 tests: recursive, hidden, extension, name glob, path pattern, type filter, invalid type, no match, start file, depth truncation (empty vs non-empty), exact max_entries, false-truncation guard, output bytes, tiny metadata, traversal, missing path, no symlink follow, deterministic order, cancellation

**Registered** — find is the 8th tool (ls, cat, grep, stat, find, workspace_list, workspace_add, workspace_remove); MCP discovery and a new `TestIntegrationFind` cover it. README and `docs/security.md` updated.

**Tests** — all pass: `gofmt -l .` clean, `go vet ./...`, `go test -count=1 ./...`, `go build ./cmd/coreutils-ai`.

## Phase 2 tool: file — complete (P1)

**Implemented**
- `internal/tools/file/schema.go` — Input/Output schemas, Tool definition; bounded `sample_bytes`, `classification` enum
- `internal/tools/file/operation.go` — bounded sample read with context checks, classification (`text|binary|unknown|special`), NUL byte → binary, valid UTF-8 → text, invalid UTF-8 → unknown, partial trailing rune trimmed at the sample boundary, special types for non-regular entries (never opened), magic-number format detection behind `detect_format`
- `internal/tools/file/handler.go` — handler using `RootResolver`
- `internal/tools/file/operation_test.go` — 18 tests: empty, UTF-8, NUL, malformed UTF-8, sample cut inside a rune, exact-size sample, default sample limit, rejected sample limits, directory as special, format on/off/short sample/unknown text, missing path, empty path, path escape, symlink follow, cancellation, large file sampled

**Registered** — file is the 9th tool (ls, cat, grep, stat, find, file, workspace_list, workspace_add, workspace_remove); MCP discovery updated. README and `docs/security.md` updated.

## Phase 2 tool: head — complete (P1)

**Implemented**
- `internal/tools/head/schema.go` — Input/Output schemas, Tool definition; bounded `lines`/`max_bytes`
- `internal/tools/head/operation.go` — streaming prefix read, byte-exact terminators (CRLF and missing final newline preserved), binary rejection from the first 8,192 bytes, `max_lines`/`max_bytes` truncation, regular files only
- `internal/tools/head/handler.go` — handler using `RootResolver`
- `internal/tools/head/operation_test.go` — 16 tests: empty, fewer lines, default 10, explicit lines, exact count, unterminated final line, CRLF, byte budget, long line, binary, directory, missing, empty path, escape, limits, cancellation

**Registered** — head is the 10th tool. MCP discovery and `TestIntegrationHead` cover it. README and `docs/security.md` updated.

## Phase 2 tool: tail — complete (P1)

**Implemented**
- `internal/tools/tail/schema.go` — Input/Output schemas, Tool definition; bounded `lines`/`max_bytes`
- `internal/tools/tail/operation.go` — reverse 32 KiB block read with bounded memory, 8 MiB scan cap, trailing-newline rule (no phantom last line), CRLF preserved, `max_lines`/`max_bytes`/`scan_limit` truncation, binary and malformed UTF-8 rejection, regular files only
- `internal/tools/tail/handler.go` — handler using `RootResolver`
- `internal/tools/tail/operation_test.go` — 19 tests: empty, single line, trailing newline, last lines with and without final newline, whole file, blank lines, CRLF, byte budget, long line, huge file read from the end, scan cap, binary, malformed UTF-8, directory, missing, empty path, escape, limits, cancellation

**Registered** — tail is the 11th tool. MCP discovery and `TestIntegrationTail` cover it. README and `docs/security.md` updated.

## Phase 2 tool: wc — complete (P1)

**Implemented**
- `internal/tools/wc/schema.go` — Input/Output schemas, Tool definition; bounded `max_scan_bytes`
- `internal/tools/wc/operation.go` — streaming 64 KiB scan, LF line count, Unicode whitespace word count, metadata byte count, optional rune count with chunk-boundary carry, `scan_complete`/`scan_limit` marking, regular files only
- `internal/tools/wc/handler.go` — handler using `RootResolver`
- `internal/tools/wc/operation_test.go` — 18 tests: empty, simple counts, final newline semantics, CRLF, whitespace boundaries, Unicode words and runes, rune across a chunk boundary, malformed UTF-8, bytes-only from metadata, single count, scan limit, exact scan size, limit validation, directory, missing, empty path, escape, cancellation

**Registered** — wc is the 12th tool. MCP discovery and `TestIntegrationWc` cover it. README and `docs/security.md` updated.

## Phase 2 tool: tree — complete (P1)

**Implemented**
- `internal/tools/tree/schema.go` — Input/Output schemas, Tool definition; bounded `max_depth`/`max_entries`/`max_output_bytes`, `directories_only`
- `internal/tools/tree/operation.go` — structured hierarchy via the shared walker, depth relative to the start path, hidden policy, include/exclude, `max_depth`/`max_entries`/`output_bytes` truncation, name-sorted deterministic order, symlinks listed but never followed, file start path rejected
- `internal/tools/tree/handler.go` — handler using `RootResolver`
- `internal/tools/tree/operation_test.go` — 19 tests: full hierarchy, deterministic order, hidden policy, empty directory, directories only, subdirectory start, depth truncation and false-truncation guard, exact and over entry budget, output bytes, include/exclude, invalid glob, missing path, file start, escape, limits, symlink not followed, cancellation

**Registered** — tree is the 13th tool. MCP discovery and `TestIntegrationTree` cover it. README and `docs/security.md` updated.

## Phase 2 tool: diff — complete (P1)

**Implemented**
- `internal/tools/diff/schema.go` — Input/Output schemas, Tool definition; `mode` enum, bounded `context`/`max_output_bytes`
- `internal/tools/diff/operation.go` — two-path compare in one root, text/binary/auto mode, byte-exact line compare except the LF separator, LCS line diff with a 1,000,000-cell cap, hunk grouping with merged context windows, `max_output_bytes`/`complexity_limit` truncation, 8 MiB per-file input cap, no shelling out
- `internal/tools/diff/handler.go` — handler using `RootResolver`
- `internal/tools/diff/operation_test.go` — 23 tests: identical, insert, delete, replace, line numbers, context lines, merged and separate hunks, trailing newline, CRLF, binary auto and forced, text mode, complexity limit, output budget, large input, missing, directory, invalid input, escape, limits, cancellation

**Registered** — diff is the 14th tool. MCP discovery and `TestIntegrationDiff` cover it. README and `docs/security.md` updated.

## Next step

All P0 and P1 tools from the plan are complete. The P2 write tools (`write`, `edit`, `mkdir`, `move`, `remove`, and the rest) need a security review before they start.