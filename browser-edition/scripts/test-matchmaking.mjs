// Unit tests for web/matchmaking.ts: public-queue payload normalization
// and the waiting-screen state fold (waiting -> matched/failed/expired).
// Same bundling pattern as test-variant-transitions.mjs.
import assert from "node:assert/strict";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import * as esbuild from "esbuild";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const outfile = path.join(mkdtempSync(path.join(tmpdir(), "matchmaking-")), "matchmaking.mjs");
await esbuild.build({
  entryPoints: [path.join(__dirname, "..", "web", "matchmaking.ts")],
  bundle: true,
  format: "esm",
  outfile,
});
const m = await import(pathToFileURL(outfile).href);

// --- normalization -----------------------------------------------------------
assert.equal(m.normalizeQueueSnapshot(undefined), undefined);
assert.equal(m.normalizeQueueSnapshot(null), undefined);
assert.equal(m.normalizeQueueSnapshot({ status: "bogus" }), undefined);
assert.deepEqual(
  m.normalizeQueueSnapshot({
    status: "waiting",
    variant: "mineiro",
    numPlayers: 4,
    position: 3,
    waitingCount: 3,
    waitedSeconds: 42,
    softTimeoutSeconds: 90,
    timedOut: false,
  }),
  {
    status: "waiting",
    variant: "mineiro",
    numPlayers: 4,
    position: 3,
    waitingCount: 3,
    waitedSeconds: 42,
    softTimeoutSeconds: 90,
    timedOut: false,
    seat: undefined,
    role: undefined,
    error_code: undefined,
    error: undefined,
  },
);
// Unknown variant/size fall back like the rest of the UI (paulista / 1x1).
const fallback = m.normalizeQueueSnapshot({ status: "waiting", variant: "carioca", numPlayers: 3 });
assert.equal(fallback.variant, "paulista");
assert.equal(fallback.numPlayers, undefined);

// --- state fold --------------------------------------------------------------
const waiting = m.nextQueueUIState(null, m.normalizeQueueSnapshot({
  status: "waiting", variant: "mineiro", numPlayers: 4,
  position: 2, waitingCount: 2, waitedSeconds: 10, softTimeoutSeconds: 90,
}));
assert.equal(waiting.phase, "waiting");
assert.equal(waiting.variant, "mineiro");
assert.equal(waiting.numPlayers, 4);
assert.equal(waiting.timedOut, false);

// Soft timeout keeps waiting, flagged for the fallback panel.
const timedOut = m.nextQueueUIState(waiting, m.normalizeQueueSnapshot({
  status: "waiting", variant: "mineiro", numPlayers: 4,
  position: 2, waitingCount: 2, waitedSeconds: 95, softTimeoutSeconds: 90, timedOut: true,
}));
assert.equal(timedOut.phase, "waiting");
assert.equal(timedOut.timedOut, true);
assert.equal(timedOut.waitedSeconds, 95);

// Matched clears the waiting screen; the bundle drags the player in.
assert.equal(
  m.nextQueueUIState(timedOut, m.normalizeQueueSnapshot({
    status: "matched", variant: "mineiro", numPlayers: 4, seat: 2, role: "guest",
  })),
  null,
);

// "none" after waiting = heartbeat expiry; variant/size survive for rejoin.
const expired = m.nextQueueUIState(waiting, m.normalizeQueueSnapshot({ status: "none" }));
assert.equal(expired.phase, "expired");
assert.equal(expired.variant, "mineiro");
assert.equal(expired.numPlayers, 4);
// Repeated "none" keeps the expired panel up.
assert.equal(m.nextQueueUIState(expired, m.normalizeQueueSnapshot({ status: "none" })).phase, "expired");
// "none" with no local state (fresh load / after cancel) stays null.
assert.equal(m.nextQueueUIState(null, m.normalizeQueueSnapshot({ status: "none" })), null);

// Failed carries the server message and keeps the queue identity.
const failed = m.nextQueueUIState(waiting, m.normalizeQueueSnapshot({
  status: "failed", variant: "mineiro", numPlayers: 4,
  error_code: "queue_match_failed", error: "boom",
}));
assert.equal(failed.phase, "failed");
assert.equal(failed.error, "boom");
assert.equal(failed.variant, "mineiro");

// Absent snapshot never disturbs local state.
assert.equal(m.nextQueueUIState(waiting, undefined), waiting);

// --- waiting clock -------------------------------------------------------------
assert.equal(m.formatWaited(0), "0:00");
assert.equal(m.formatWaited(7), "0:07");
assert.equal(m.formatWaited(95), "1:35");
assert.equal(m.formatWaited(723), "12:03");
assert.equal(m.formatWaited(-5), "0:00");

// --- live queue counts -------------------------------------------------------
assert.equal(m.normalizeQueueCounts(undefined), undefined);
assert.equal(m.normalizeQueueCounts(null), undefined);
const counts = m.normalizeQueueCounts({
  paulista: { "2": 1, "4": 3 },
  mineiro: { "2": -2, "4": 2.9 },
});
assert.deepEqual(counts, {
  paulista: { "2": 1, "4": 3 },
  mineiro: { "2": 0, "4": 2 },
});
assert.equal(m.queueCountFor(counts, "paulista", 2), 1);
assert.equal(m.queueCountFor(counts, "paulista", 4), 3);
assert.equal(m.queueCountFor(counts, "mineiro", 2), 0);
assert.equal(m.queueCountFor(counts, "mineiro", 4), 2);
assert.equal(m.queueCountFor(null, "paulista", 2), 0);
assert.equal(m.variantTotalQueueCount(counts, "paulista"), 4);
assert.equal(m.variantTotalQueueCount(counts, "mineiro"), 2);
assert.equal(m.missingPlayersToStart(0, 2), 2);
assert.equal(m.missingPlayersToStart(1, 2), 1);
assert.equal(m.missingPlayersToStart(0, 4), 4);
assert.equal(m.missingPlayersToStart(2, 4), 2);
assert.equal(m.missingPlayersToStart(3, 4), 1);

console.log("matchmaking tests passed");
