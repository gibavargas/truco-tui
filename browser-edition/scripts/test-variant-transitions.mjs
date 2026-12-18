// Unit tests for web/variant.ts: variant rules the UI mirrors and the
// lobby -> table view transition (host start drags every guest to the
// table, with a stable "starting" state while the match snapshot is
// still in flight). Same bundling pattern as test-boot-progress.mjs.
import assert from "node:assert/strict";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import * as esbuild from "esbuild";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const outfile = path.join(mkdtempSync(path.join(tmpdir(), "variant-")), "variant.mjs");
await esbuild.build({
  entryPoints: [path.join(__dirname, "..", "web", "variant.ts")],
  bundle: true,
  format: "esm",
  outfile,
});
const v = await import(pathToFileURL(outfile).href);

// --- variant normalization / bundle precedence ------------------------------
assert.equal(v.normalizeVariant("mineiro"), "mineiro");
assert.equal(v.normalizeVariant(" Mineiro "), "mineiro");
assert.equal(v.normalizeVariant("paulista"), "paulista");
assert.equal(v.normalizeVariant(undefined), "paulista");
assert.equal(v.normalizeVariant("carioca"), "paulista");

// Guest in the lobby sees the host-announced variant before the start,
// even if the mirrored top-level field has not caught up.
assert.equal(
  v.bundleVariant({ variant: "paulista", lobby: { variant: "mineiro" } }),
  "mineiro",
);
// During the match, match.Variant is authoritative.
assert.equal(
  v.bundleVariant({ variant: "paulista", lobby: { variant: "paulista" }, match: { Variant: "mineiro" } }),
  "mineiro",
);
assert.equal(v.bundleVariant(null), "paulista");
assert.equal(v.bundleVariant({}), "paulista");

// --- stake ladders ------------------------------------------------------------
assert.deepEqual(v.stakeLadder("paulista"), [1, 3, 6, 9, 12]);
assert.deepEqual(v.stakeLadder("mineiro"), [2, 4, 6, 10, 12]);
assert.equal(v.initialStake("paulista"), 1);
assert.equal(v.initialStake("mineiro"), 2);
assert.equal(v.nextStakeFor("paulista", 1), 3);
assert.equal(v.nextStakeFor("paulista", 6), 9);
assert.equal(v.nextStakeFor("mineiro", 2), 4);
assert.equal(v.nextStakeFor("mineiro", 4), 6);
assert.equal(v.nextStakeFor("mineiro", 6), 10);
assert.equal(v.nextStakeFor("mineiro", 10), 12);
assert.equal(v.nextStakeFor("mineiro", 12), 12);
assert.equal(v.nextStakeFor("paulista", 12), 12);

// --- special hands --------------------------------------------------------------
assert.equal(v.specialHandThreshold("paulista"), 11);
assert.equal(v.specialHandThreshold("mineiro"), 10);
assert.equal(v.specialHandPlayStake("paulista"), 3);
assert.equal(v.specialHandPlayStake("mineiro"), 4);
assert.equal(v.specialHandRefuseStake("paulista"), 1);
assert.equal(v.specialHandRefuseStake("mineiro"), 2);
assert.equal(v.ferroStake("paulista"), 1);
assert.equal(v.ferroStake("mineiro"), 2);

// --- manilhas -------------------------------------------------------------------
const zap = { Rank: "4", Suit: "Paus" };
const copas = { Rank: "7", Suit: "Copas" };
const espadilha = { Rank: "A", Suit: "Espadas" };
const picaFumo = { Rank: "7", Suit: "Ouros" };
for (const card of [zap, copas, espadilha, picaFumo]) {
  assert.equal(v.isManilhaCard(card, "mineiro", ""), true, `${card.Rank} ${card.Suit}`);
}
// Same ranks, wrong suits are ordinary in mineiro.
assert.equal(v.isManilhaCard({ Rank: "4", Suit: "Copas" }, "mineiro", ""), false);
assert.equal(v.isManilhaCard({ Rank: "7", Suit: "Paus" }, "mineiro", ""), false);
assert.equal(v.isManilhaCard({ Rank: "A", Suit: "Paus" }, "mineiro", ""), false);
// Paulista: every card of the manilha rank, whatever the suit.
assert.equal(v.isManilhaCard({ Rank: "7", Suit: "Paus" }, "paulista", "7"), true);
assert.equal(v.isManilhaCard(zap, "paulista", "7"), false);
assert.equal(v.isManilhaCard(zap, "paulista", "4"), true);
assert.equal(v.isManilhaCard({ Rank: "", Suit: "" }, "mineiro", ""), false);

// Fixed manilha order beats any ordinary card, zap on top.
assert.ok(v.cardPowerFor(zap, "mineiro", "") > v.cardPowerFor(copas, "mineiro", ""));
assert.ok(v.cardPowerFor(copas, "mineiro", "") > v.cardPowerFor(espadilha, "mineiro", ""));
assert.ok(v.cardPowerFor(espadilha, "mineiro", "") > v.cardPowerFor(picaFumo, "mineiro", ""));
assert.ok(v.cardPowerFor(picaFumo, "mineiro", "") > v.cardPowerFor({ Rank: "3", Suit: "Paus" }, "mineiro", ""));
// Paulista manilha suits: paus > copas > espadas > ouros.
assert.ok(
  v.cardPowerFor({ Rank: "7", Suit: "Paus" }, "paulista", "7") >
    v.cardPowerFor({ Rank: "7", Suit: "Ouros" }, "paulista", "7"),
);

// --- lobby -> table transition ----------------------------------------------------
// Setup / idle.
assert.equal(v.resolveView(null), "setup");
assert.equal(v.resolveView({ mode: "idle" }), "setup");
// Guest waiting in the lobby.
assert.equal(v.resolveView({ mode: "client_lobby", lobby: { started: false } }), "lobby");
assert.equal(v.resolveView({ mode: "host_lobby", lobby: { started: false } }), "lobby");
// Host started but the match snapshot has not landed yet: stable
// "starting" state, never setup or an empty table, for every signal.
assert.equal(v.resolveView({ mode: "client_lobby", lobby: { started: true } }), "starting");
assert.equal(v.resolveView({ mode: "client_match", lobby: { started: true } }), "starting");
assert.equal(v.resolveView({ mode: "host_match", lobby: { started: true } }), "starting");
assert.equal(v.resolveView({ mode: "client_lobby", lobby: { started: false } }, true), "starting");
// Match present: dragged to the table regardless of mode string.
assert.equal(v.resolveView({ mode: "client_match", lobby: { started: true }, match: {} }), "game");
assert.equal(v.resolveView({ mode: "client_lobby", lobby: { started: true }, match: {} }), "game");
assert.equal(v.resolveView({ mode: "host_match", match: {} }), "game");
assert.equal(v.resolveView({ mode: "offline_match", match: {} }), "game");

// match_started flag lifecycle: set by the event, kept while waiting,
// cleared by the match arriving or by leaving the session.
let seen = false;
seen = v.nextMatchStartedSeen(seen, { mode: "client_lobby", lobby: { started: false } }, ["match_started"]);
assert.equal(seen, true);
seen = v.nextMatchStartedSeen(seen, { mode: "client_lobby", lobby: { started: true } }, []);
assert.equal(seen, true, "flag survives polls without new events");
seen = v.nextMatchStartedSeen(seen, { mode: "client_match", lobby: { started: true }, match: {} }, []);
assert.equal(seen, false, "match arrival clears the flag");
seen = v.nextMatchStartedSeen(true, { mode: "idle" }, []);
assert.equal(seen, false, "leaving to idle clears the flag");
seen = v.nextMatchStartedSeen(false, { mode: "client_lobby", lobby: { started: false } }, ["chat"]);
assert.equal(seen, false, "unrelated events do not set the flag");

console.log("variant/transition tests passed");
