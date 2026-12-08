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
- Verified complete: no `npm/`, no `scripts/build-platforms.mjs`, no `node`/`npm`/`npx`/`package.json` references in coreutils.ai source (only FableCut's own `package.json` in the ignored clone)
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
- Updated test helpers in `budget_test.go`, `server_test.go`, `integration/mcp_test.go` to use registry; updated tool count expectation (2→5)

**Tests** — all pass: `go test -count=1 ./...` all packages ok

**Next step**
- Phase 2: Shared primitives (traversal walker, glob semantics, text line reader, binary handling, output budgets)
- Then Phase 2 tools: `grep`
