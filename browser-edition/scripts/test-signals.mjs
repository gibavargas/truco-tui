import assert from "node:assert/strict";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import * as esbuild from "esbuild";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const outfile = path.join(mkdtempSync(path.join(tmpdir(), "signals-")), "signals.mjs");
await esbuild.build({
  entryPoints: [path.join(__dirname, "..", "web", "signals.ts")],
  bundle: true,
  format: "esm",
  outfile,
});
const { PARTNER_SIGNALS, renderSignalPopover, signalBadgeLabel } = await import(pathToFileURL(outfile).href);

assert.equal(PARTNER_SIGNALS.length, 5, "5 visual signals");
const closed = renderSignalPopover(false, "pt-BR", false);
assert.equal(closed, "", "closed popover renders empty");

const openPt = renderSignalPopover(true, "pt-BR", false);
assert.ok(openPt.includes('data-send-signal="zap"'), "zap button");
assert.ok(openPt.includes('data-send-signal="liso"'), "liso button");

assert.ok(signalBadgeLabel("zap", false, "pt-BR").includes("Zap"));
assert.ok(signalBadgeLabel("zap", true, "pt-BR").includes("flagrado"));
assert.ok(signalBadgeLabel("caught", true, "en-US").includes("spotted"));

console.log("test-signals: ok");
