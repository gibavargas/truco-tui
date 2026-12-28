import assert from "node:assert/strict";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import * as esbuild from "esbuild";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const outfile = path.join(mkdtempSync(path.join(tmpdir(), "share-card-")), "share-card.mjs");
await esbuild.build({
  entryPoints: [path.join(__dirname, "..", "web", "share-card.ts")],
  bundle: true,
  format: "esm",
  outfile,
});
const { buildMatchShareText } = await import(pathToFileURL(outfile).href);

const pt = buildMatchShareText({
  locale: "pt-BR",
  youWon: true,
  usScore: 12,
  themScore: 0,
  variant: "mineiro",
  numPlayers: 4,
  series: { team0_wins: 2, team1_wins: 1, matches_played: 3, target_wins: 2 },
});
assert.ok(pt.includes("Mineiro"), "variant included");
assert.ok(pt.includes("12×0"), "score included");
assert.ok(pt.includes("De lavada!"), "shutout tag included");
assert.ok(pt.includes("Série 2×1"), "series tag included");
assert.ok(pt.includes("https://truco.jvguidi.com.br"), "url included");

const en = buildMatchShareText({
  locale: "en-US",
  youWon: false,
  usScore: 10,
  themScore: 12,
  variant: "paulista",
  numPlayers: 2,
});
assert.ok(en.includes("Close match"), "en loss wording");
assert.ok(en.includes("Paulista"), "en variant");

console.log("test-share-card: ok");
