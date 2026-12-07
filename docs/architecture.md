# Architecture

`coreutils.ai` exposes filesystem and text utilities as individual MCP tools over stdio.

## Server

`internal/mcpserver/server.go` builds one `mcp.Server` (name `coreutils.ai`, build-injected version) and registers `ls` and `cat` via `mcp.AddTool`. The server runs over `mcp.StdioTransport`. Stdout carries only protocol messages; diagnostics go to stderr through the application `slog` logger.

`internal/app/app.go` opens the workspace `os.Root` once and injects it into both tools. `cmd/coreutils-ai/main.go` loads `COREUTILS_WORKSPACE` and runs the app, handling `SIGINT` for clean shutdown.

## Filesystem root

`internal/fsroot/` is the foundation. `os.OpenRoot(workspace)` is called once at startup and the handle lives for the process. Every tool operation uses it; untrusted tool arguments are never passed to `os.Open`/`os.ReadFile` directly.

`fsroot.ValidatePath` enforces the path contract before any operation:
- rejects empty paths and NUL bytes,
- rejects absolute paths and volume-qualified (drive/UNC) paths,
- rejects `..` traversal,
- rejects malformed/empty segments,
- normalizes Windows separators to POSIX forward slashes and preserves Unicode.

Validation returns coded errors (`INVALID_INPUT`, `PATH_OUTSIDE_WORKSPACE`).

`os.Root` confines operations to the opened tree, including symlink resolutions that would escape. It is not a full OS sandbox (mount traversals, bind mounts, `/proc`, device files are not prohibited). See `docs/security.md`.

## Tools

Each tool lives in `internal/tools/<name>/` with `schema.go`, `handler.go`, `operation.go`, `operation_test.go`.

- `schema.go` builds the JSON Schema explicitly with `github.com/google/jsonschema-go` (the same library the MCP Go SDK uses internally) so generated schema and runtime validation agree. Structs disallow `additionalProperties`, so unknown arguments fail.
- `handler.go` adapts the operation to the SDK's typed tool handler signature.
- `operation.go` implements bounded streaming/iteration, defaults, hard maximums, cancellation, and structured output.

Tool schemas and runtime validation are verified against each other in `internal/mcpserver/server_test.go` and `integration/mcp_test.go`.

## Error model

Errors are coded (`internal/errors/Error` with a `Code` field) and mapped from filesystem errors (`NOT_FOUND`, `NOT_FILE`, `PERMISSION_DENIED`, `IO_ERROR`). Tool failures are reported as MCP tool results with `isError: true`, never as silent empty output.

## What is not implemented

No shell execution, no Cobra/Viper/Zap, no custom JSON-RPC, no third-party filesystem abstraction, no postinstall/runtime network downloads. Only `ls` and `cat` exist; the remaining planned tools are deliberately absent.
