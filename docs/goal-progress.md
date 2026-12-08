# Goal Progress Log

## Baseline (Phase 0) — complete

**Environment**
- OS/arch: windows/amd64
- Go version: go1.26.5
- coreutils.ai executable: `coreutils.ai.exe` (11,941,888 bytes), built 2026-12-08
- COREUTILS_WORKSPACE: not set
- FableCut clone: `D:\shekhar\github\coreutils.ai\FableCut` (gitignored, untracked, read-only benchmark)
  - Branch: `main`, HEAD: `d68511a` ("Docs: send a Studio project to another device (Open a .zip) (#189)")
  - Working tree: clean
  - Language: JavaScript/Node.js (zero-dependency browser video editor)
  - MCP server: `mcp-server.js`, 20+ MCP tools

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
- `internal/roots/registry.go` — concurrency-safe root registry with stable session IDs (`root-1`, `root-2`, ...), startup roots protected, `Close()` for all roots, `Resolve()` for tool root selection (empty ID → single root or INVALID_INPUT if multiple)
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
- `internal/tools/grep/operation_test.go` — 13 tests using real FableCut content as reference repo: literal, regex, case-insensitive, empty pattern, invalid regex, no match, recursive, hidden excluded/included, include/exclude globs, max matches, line numbers, multiple files

**Registered** — grep tool registered in MCP server as 6th tool (ls, cat, grep, workspace_list, workspace_add, workspace_remove)

**Tests** — all pass: `go test -count=1 ./...` all packages ok

## Next step

No further phases required. grep (P0) is complete. All Go checks pass.