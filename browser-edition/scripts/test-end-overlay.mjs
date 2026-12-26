// Unit tests for web/end-overlay.ts: the end-of-match overlay must offer
// "Voltar ao menu" (and the rematch, offline) through the same
// [data-agent-action] hooks as every other table button. Regression test
// for issue #370, where the overlay buttons had no agent hook and the
// dock's reset button was inert under the modal.
import assert from "node:assert/strict";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import * as esbuild from "esbuild";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const outfile = path.join(mkdtempSync(path.join(tmpdir(), "end-overlay-")), "end-overlay.mjs");
await esbuild.build({
  entryPoints: [path.join(__dirname, "..", "web", "end-overlay.ts")],
  bundle: true,
  format: "esm",
  outfile,
});
const { renderEndOfMatchOverlay } = await import(pathToFileURL(outfile).href);

const base = {
  locale: "pt-BR",
  youWon: true,
  usScore: 12,
  themScore: 10,
  online: false,
  playerName: "João",
  numPlayers: 2,
  variant: "paulista",
  busyForm: "",
};

// Offline win: overlay offers rematch + back to menu, both agent-hooked.
const win = renderEndOfMatchOverlay(base);
assert.ok(win.includes("overlay-layer-end"), "end overlay layer");
assert.ok(win.includes("Vitória!"), "win title");
assert.ok(
  /data-agent-action="reset"[^>]*>Voltar ao menu</.test(win),
  "overlay offers Voltar ao menu via data-agent-action=reset",
);
assert.ok(
  /data-agent-action="rematch"[^>]*>Jogar novamente</.test(win),
  "offline overlay offers rematch via data-agent-action=rematch",
);
assert.ok(win.includes('data-api-action="reset"'), "reset form action");
assert.ok(win.includes('value="João"'), "rematch keeps player name");

// Online: no rematch form, reset is the primary (and only) action.
const online = renderEndOfMatchOverlay({ ...base, online: true });
assert.ok(!online.includes('data-agent-action="rematch"'), "online has no rematch");
assert.ok(
  /class="primary-button" data-agent-action="reset"/.test(online),
  "online reset is primary",
);

// Loss + en-US: labels follow the locale, hooks stay put.
const loss = renderEndOfMatchOverlay({
  ...base, locale: "en-US", youWon: false, usScore: 9, themScore: 12,
});
assert.ok(/data-agent-action="reset"[^>]*>Back to menu</.test(loss), "en reset label");
assert.ok(loss.includes("overlay-card-loss"), "loss card");

// Busy reset: button disabled with the busy label, hook preserved.
const busy = renderEndOfMatchOverlay({ ...base, busyForm: "reset" });
assert.ok(/data-agent-action="reset" type="submit" disabled/.test(busy), "busy reset disabled");

// Player name is escaped in the rematch form.
const evil = renderEndOfMatchOverlay({ ...base, playerName: '"><script>' });
assert.ok(!evil.includes('"><script>'), "player name escaped");

console.log("end-overlay tests passed");
