import assert from "node:assert/strict";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import * as esbuild from "esbuild";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const outfile = path.join(mkdtempSync(path.join(tmpdir(), "stream-")), "stream.mjs");
await esbuild.build({
  entryPoints: [path.join(__dirname, "..", "web", "stream.ts")],
  bundle: true,
  format: "esm",
  outfile,
});
const { buildStreamUrl } = await import(pathToFileURL(outfile).href);

const u1 = buildStreamUrl("ABC123", "");
assert.equal(u1, "/api/stream?session_id=ABC123&slim=1");

const u2 = buildStreamUrl("ABC123", "deadbeef01234567");
assert.equal(u2, "/api/stream?session_id=ABC123&slim=1&last_rev=deadbeef01234567");

console.log("test-stream: ok");
