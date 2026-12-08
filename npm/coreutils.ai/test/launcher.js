// Launcher tests for the coreutils.ai npm package.
// These tests exercise the CommonJS launcher without requiring publication.

"use strict";

const path = require("path");
const fs = require("fs");
const { execFileSync, spawn } = require("child_process");
const { test } = require("node:test");
const assert = require("node:assert");
const os = require("os");

const ROOT = path.resolve(path.dirname(path.dirname(path.dirname(__dirname))));
const BIN = path.join(__dirname, "..", "bin", "index.js");
const PLATFORM = `${process.platform}-${process.arch}`;
const EXE = process.platform === "win32" ? "coreutils-ai.exe" : "coreutils-ai";
const PLATFORM_DIR = path.join(ROOT, "npm", "platforms", PLATFORM);
const BINARY_PATH = path.join(PLATFORM_DIR, EXE);

let builtBinary = false;

function buildBinary() {
  try {
    fs.mkdirSync(PLATFORM_DIR, { recursive: true });
    execFileSync("go", ["build", "-o", BINARY_PATH, "./cmd/coreutils-ai"], {
      cwd: ROOT,
      stdio: "ignore",
    });
    builtBinary = true;
  } catch (e) {
    builtBinary = false;
  }
}

test("platformKey returns platform-arch", (t) => {
  const mod = require(BIN);
  assert.strictEqual(mod.platformKey(), PLATFORM);
});

test("PLATFORMS has exactly six entries with correct package names", (t) => {
  const mod = require(BIN);
  const expected = {
    "win32-x64": "coreutils.ai-win32-x64",
    "win32-arm64": "coreutils.ai-win32-arm64",
    "linux-x64": "coreutils.ai-linux-x64",
    "linux-arm64": "coreutils.ai-linux-arm64",
    "darwin-x64": "coreutils.ai-darwin-x64",
    "darwin-arm64": "coreutils.ai-darwin-arm64",
  };
  assert.strictEqual(Object.keys(mod.PLATFORMS).length, 6);
  for (const [k, v] of Object.entries(expected)) {
    assert.ok(mod.PLATFORMS[k], `missing platform ${k}`);
    assert.strictEqual(mod.PLATFORMS[k].pkg, v);
  }
});

test("executableName appends .exe on windows", (t) => {
  const mod = require(BIN);
  assert.strictEqual(mod.executableName({ goos: "windows", goarch: "amd64" }), "coreutils-ai.exe");
  assert.strictEqual(mod.executableName({ goos: "linux", goarch: "amd64" }), "coreutils-ai");
});

test("launcher module exports the expected API surface", (t) => {
  const mod = require(BIN);
  assert.ok(mod.PLATFORMS);
  assert.ok(typeof mod.platformKey === "function");
  assert.ok(typeof mod.executableName === "function");
  assert.ok(typeof mod.resolveExecutable === "function");
});

test("resolveExecutable resolves via local source-tree fallback", (t) => {
  if (!builtBinary) {
    t.skip("native binary could not be built; skipping resolution test");
  }
  const mod = require(BIN);
  const resolved = mod.resolveExecutable();
  assert.strictEqual(resolved, BINARY_PATH);
  assert.ok(fs.existsSync(resolved));
});

test("native binary is a regular file", (t) => {
  if (!builtBinary) {
    t.skip("native binary could not be built; skipping executable test");
  }
  const stats = fs.statSync(BINARY_PATH);
  assert.ok(stats.isFile());
});

test("README and bin are present in package files", (t) => {
  const pkg = require(path.join(__dirname, "..", "package.json"));
  assert.ok(pkg.files.includes("bin/index.js"));
  assert.strictEqual(pkg.bin["coreutils.ai"], "bin/index.js");
});

// Exit-code propagation: when the native binary cannot be resolved, the
// launcher must exit non-zero rather than masking the failure. Run in a
// subprocess using a temp copy of the launcher so no local binary exists.
test("resolveExecutable exits non-zero when binary is missing", async (t) => {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "cua-launch-test-"));
  try {
    fs.copyFileSync(BIN, path.join(tmp, "index.js"));
    const child = spawn(process.execPath, [
      "-e",
      `const mod = require(${JSON.stringify(path.join(tmp, "index.js"))}); mod.resolveExecutable();`,
    ]);
    const code = await new Promise((resolve) => {
      child.on("close", (c) => resolve(c));
      child.on("error", (e) => {
        t.fail(`failed to spawn: ${e.message}`);
        resolve(-1);
      });
      setTimeout(() => {
        child.kill();
        resolve(-2);
      }, 5000);
    });
    assert.notStrictEqual(code, 0, "expected non-zero exit when binary missing");
  } finally {
    fs.rmSync(tmp, { recursive: true, force: true });
  }
});

test("unsupported platform is not in the platform map", (t) => {
  const mod = require(BIN);
  assert.ok(!mod.PLATFORMS["solaris-x64"]);
  assert.ok(!mod.PLATFORMS["win32-ia32"]);
});

// Build the native binary before resolution-dependent tests run.
buildBinary();
