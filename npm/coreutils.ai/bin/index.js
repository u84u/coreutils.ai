#!/usr/bin/env node
// CommonJS launcher for the coreutils.ai native executable.
// No MCP logic, no utility implementations, no network downloads live here.

"use strict";

const path = require("path");
const fs = require("fs");
const { spawn } = require("child_process");

// Native executable produced by `scripts/build-platforms.mjs` for each of the
// six supported target triples.
const PLATFORMS = {
  "win32-x64": { pkg: "coreutils.ai-win32-x64", goos: "windows", goarch: "amd64" },
  "win32-arm64": { pkg: "coreutils.ai-win32-arm64", goos: "windows", goarch: "arm64" },
  "linux-x64": { pkg: "coreutils.ai-linux-x64", goos: "linux", goarch: "amd64" },
  "linux-arm64": { pkg: "coreutils.ai-linux-arm64", goos: "linux", goarch: "arm64" },
  "darwin-x64": { pkg: "coreutils.ai-darwin-x64", goos: "darwin", goarch: "amd64" },
  "darwin-arm64": { pkg: "coreutils.ai-darwin-arm64", goos: "darwin", goarch: "arm64" },
};

function die(code, message) {
  process.stderr.write(message + "\n");
  process.exit(code);
}

function executableName(info) {
  return info.goos === "windows" ? "coreutils-ai.exe" : "coreutils-ai";
}

// Resolve the native executable for the current host platform.
function resolveExecutable() {
  const platform = `${process.platform}-${process.arch}`;
  const info = PLATFORMS[platform];
  if (!info) {
    const supported = Object.keys(PLATFORMS).join(", ");
    die(1, `coreutils.ai: unsupported platform "${platform}". Supported: ${supported}`);
  }

  // 1. Installed optional dependency (real npm install layout).
  let resolved;
  try {
    resolved = require.resolve(info.pkg);
  } catch (e) {
    resolved = null;
  }
  if (resolved) {
    const bin = path.join(path.dirname(resolved), executableName(info));
    if (fs.existsSync(bin)) {
      return bin;
    }
  }

  // 2. Local source-tree layout (development without `npm install`).
  const local = path.join(__dirname, "..", "..", "platforms", platform, executableName(info));
  if (fs.existsSync(local)) {
    return local;
  }

  die(1, `coreutils.ai: native executable for "${platform}" not found. Install the optional dependency "${info.pkg}" or build it with scripts/build-platforms.mjs.`);
}

function main() {
  const bin = resolveExecutable();
  const args = process.argv.slice(2);

  const child = spawn(bin, args, { stdio: "inherit" });

  // Forward termination signals to the child.
  for (const sig of ["SIGINT", "SIGTERM", "SIGBREAK"]) {
    process.on(sig, () => {
      try { child.kill(sig); } catch (e) { /* best effort */ }
    });
  }

  child.on("close", (code, signal) => {
    if (signal) {
      process.exit(128);
    }
    process.exit(code == null ? 1 : code);
  });

  child.on("error", (e) => {
    process.stderr.write(`coreutils.ai: failed to spawn ${bin}: ${e.message}\n`);
    process.exit(1);
  });
}

function platformKey() {
  return `${process.platform}-${process.arch}`;
}

module.exports = { PLATFORMS, platformKey, executableName, resolveExecutable };

if (require.main === module) {
  main();
}
