import { readFileSync, statSync } from "node:fs";
import { mkdir, cp, readFile, writeFile, rename } from "node:fs/promises";
import { createHash } from "node:crypto";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { execFileSync } from "node:child_process";
import * as esbuild from "esbuild";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const browserEditionDir = path.resolve(__dirname, "..");
const rootDir = path.resolve(browserEditionDir, "..");
const outdir = process.env.TRUCO_BROWSER_OUTDIR || path.join(browserEditionDir, "dist");

await mkdir(outdir, { recursive: true });
await mkdir(path.join(outdir, "assets"), { recursive: true });

// The solo engine is the same Go rules/CPU package used by the server. Build
// it for js/wasm so solo matches remain playable when the API is unreachable.
// -trimpath keeps the hashed filename deterministic across build directories;
// -ldflags="-s -w" strips debug symbols to trim download bytes.
const wasmPath = path.join(outdir, "assets", "truco.wasm");
execFileSync("go", ["build", "-trimpath", "-ldflags=-s -w", "-o", wasmPath, "./cmd/truco-wasm"], {
  cwd: rootDir,
  env: { ...process.env, GOOS: "js", GOARCH: "wasm", CGO_ENABLED: "0" },
  stdio: "inherit",
});
const goRoot = execFileSync("go", ["env", "GOROOT"], { encoding: "utf8" }).trim();
await cp(path.join(goRoot, "lib", "wasm", "wasm_exec.js"), path.join(outdir, "assets", "wasm_exec.js"));

await esbuild.build({
  entryPoints: [path.join(browserEditionDir, "web", "main.ts")],
  bundle: true,
  format: "esm",
  target: ["es2022"],
  minify: true,
  sourcemap: false,
  outfile: path.join(outdir, "assets", "app.js"),
});

await esbuild.build({
  entryPoints: [path.join(browserEditionDir, "web", "styles.css")],
  bundle: true,
  minify: true,
  sourcemap: false,
  outfile: path.join(outdir, "assets", "app.css"),
});

// Compute content hashes for cache-busting
function fileHash(filePath) {
  const buf = readFileSync(filePath);
  return createHash("md5").update(buf).digest("hex").slice(0, 8);
}

const jsHash = fileHash(path.join(outdir, "assets", "app.js"));
const cssHash = fileHash(path.join(outdir, "assets", "app.css"));
const wasmHash = fileHash(wasmPath);
const wasmExecHash = fileHash(path.join(outdir, "assets", "wasm_exec.js"));

const jsName = `app.${jsHash}.js`;
const cssName = `app.${cssHash}.css`;
const wasmName = `truco.${wasmHash}.wasm`;
const wasmExecName = `wasm_exec.${wasmExecHash}.js`;

await rename(path.join(outdir, "assets", "app.js"), path.join(outdir, "assets", jsName));
await rename(path.join(outdir, "assets", "app.css"), path.join(outdir, "assets", cssName));
await rename(wasmPath, path.join(outdir, "assets", wasmName));
await rename(path.join(outdir, "assets", "wasm_exec.js"), path.join(outdir, "assets", wasmExecName));

// Inject hashed filenames and real bundle sizes into index.html. The boot
// skeleton uses the byte counts to show honest download progress.
const jsBytes = statSync(path.join(outdir, "assets", jsName)).size;
const cssBytes = statSync(path.join(outdir, "assets", cssName)).size;
const wasmBytes = statSync(path.join(outdir, "assets", wasmName)).size;
let html = await readFile(path.join(browserEditionDir, "web", "index.html"), "utf8");
html = html.replace("assets/app.css", `assets/${cssName}`);
html = html.replace("assets/app.js", `assets/${jsName}`);
html = html.replace("assets/wasm_exec.js", `assets/${wasmExecName}`);
html = html.replace("assets/truco.wasm", `assets/${wasmName}`);
html = html.replace("__TRUCO_JS_BYTES__", String(jsBytes));
html = html.replace("__TRUCO_CSS_BYTES__", String(cssBytes));
await writeFile(path.join(outdir, "index.html"), html, "utf8");

const publicDir = path.join(browserEditionDir, "public");
await cp(publicDir, outdir, { recursive: true });

console.log(`Browser frontend bundled to ${path.relative(rootDir, outdir)}`);
console.log(`  CSS: ${cssName}`);
console.log(`  JS:  ${jsName} (${jsBytes} bytes)`);
console.log(`  WASM: ${wasmName} (${wasmBytes} bytes)`);
console.log(`  WASM exec: ${wasmExecName}`);
console.log(`  CSS bytes: ${cssBytes}`);
