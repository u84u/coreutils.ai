#!/usr/bin/env node
// Builds the six release platform binaries for the npm distribution.
//
// Usage: node scripts/build-platforms.mjs
//
// Requires Go 1.26.5 in PATH. Emits binaries into npm/platforms/<platform>/.

import { execFileSync } from "child_process";
import { fileURLToPath } from "url";
import fs from "fs";
import path from "path";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const VERSION = fs.readFileSync(path.join(ROOT, "VERSION"), "utf8").trim();
const LDFLAGS = `-s -w -X github.com/u84u/coreutils.ai/internal/version.Version=${VERSION}`;

const TARGETS = [
  { goos: "windows", goarch: "amd64", npm: "win32-x64", ext: ".exe" },
  { goos: "windows", goarch: "arm64", npm: "win32-arm64", ext: ".exe" },
  { goos: "linux", goarch: "amd64", npm: "linux-x64", ext: "" },
  { goos: "linux", goarch: "arm64", npm: "linux-arm64", ext: "" },
  { goos: "darwin", goarch: "amd64", npm: "darwin-x64", ext: "" },
  { goos: "darwin", goarch: "arm64", npm: "darwin-arm64", ext: "" },
];

function main() {
  for (const t of TARGETS) {
    const dir = path.join(ROOT, "npm", "platforms", t.npm);
    fs.mkdirSync(dir, { recursive: true });
    const out = path.join(dir, `coreutils-ai${t.ext}`);
    const env = { ...process.env, CGO_ENABLED: "0", GOOS: t.goos, GOARCH: t.goarch };
    execFileSync(
      "go",
      ["build", "-trimpath", "-buildvcs=false", "-ldflags", LDFLAGS, "-o", out, "./cmd/coreutils-ai"],
      { env, cwd: ROOT, stdio: "inherit" }
    );
    console.log(`ok ${t.npm} -> ${out} (version=${VERSION})`);
  }
}

main();
