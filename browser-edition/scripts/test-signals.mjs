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

// Verify event_* i18n keys for partner_signal and rematch_updated never fall
// back to raw key names in either locale.
const i18nOutfile = path.join(mkdtempSync(path.join(tmpdir(), "i18n-signals-")), "i18n.mjs");
await esbuild.build({
  entryPoints: [path.join(__dirname, "..", "web", "i18n.ts")],
  bundle: true,
  format: "esm",
  outfile: i18nOutfile,
});
const { translate } = await import(pathToFileURL(i18nOutfile).href);
for (const locale of ["pt-BR", "en-US"]) {
  for (const key of ["event_partner_signal", "event_rematch_updated"]) {
    const val = translate(locale, key);
    assert.notEqual(val, key, `${locale} missing translation for ${key}`);
    assert.ok(val.trim().length > 0, `${locale} empty translation for ${key}`);
  }
}

console.log("test-signals: ok");
