// Unit tests for web/connection.ts automatic slow-connection detection and
// adaptation policies. Bundles the TS module with esbuild and exercises the
// pure state machine in Node (no browser required).
import assert from "node:assert/strict";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import * as esbuild from "esbuild";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const outfile = path.join(mkdtempSync(path.join(tmpdir(), "connection-")), "connection.mjs");
await esbuild.build({
  entryPoints: [path.join(__dirname, "..", "web", "connection.ts")],
  bundle: true,
  format: "esm",
  outfile,
});
const conn = await import(pathToFileURL(outfile).href);

// 1. Safari/iOS (no navigator.connection): defaults to fast and detects slow/2G
//    purely from ResourceTiming transfer speed and active RTT probes.
{
  const hint = conn.readNavigatorConnectionHint({});
  assert.deepEqual(hint, {});
  const monitor = conn.createConnectionMonitor(hint);
  assert.equal(monitor.tier, "fast");

  // GPRS-like download: 24 KB in 5 seconds (~4.8 KB/s < 12 KB/s) -> very-slow immediately.
  const changed = conn.recordTransferSample(monitor, 24_000, 5000);
  assert.equal(changed, true);
  assert.equal(monitor.tier, "very-slow");
  assert.equal(conn.shouldAvoidWasmSolo(monitor.tier, false), true);
  assert.equal(conn.shouldDegradeVisuals(monitor.tier), true);
  assert.equal(conn.shouldDeferFonts(monitor.tier), true);
  assert.equal(conn.bootTimeoutForTier(monitor.tier), 45_000);

  // If WASM is already loaded in memory, keep using it rather than breaking solo.
  assert.equal(conn.shouldAvoidWasmSolo(monitor.tier, true), false);

  // Generalized server-first solo (#375): even on "fast" connections, solo uses
  // the server API first instead of forcing a ~3.5 MB truco.wasm download.
  assert.equal(conn.shouldAvoidWasmSolo("fast", false), true);
  assert.equal(conn.shouldAvoidWasmSolo("fast", true), false);
}

// 2. Passive NetworkInformation hints (Chromium/Android): 2g/slow-2g -> very-slow,
//    3g/saveData -> slow, and saveData acts as a floor against upgrading to fast.
{
  const m2g = conn.createConnectionMonitor(conn.readNavigatorConnectionHint({
    connection: { effectiveType: "2g", saveData: false },
  }));
  assert.equal(m2g.tier, "very-slow");

  const mSaveData = conn.createConnectionMonitor(conn.readNavigatorConnectionHint({
    connection: { effectiveType: "4g", saveData: true },
  }));
  assert.equal(mSaveData.tier, "slow");
  // Even many fast RTT samples must not override saveData floor.
  for (let i = 0; i < 6; i++) {
    conn.recordRttSample(mSaveData, 40);
  }
  assert.equal(mSaveData.tier, "slow");
}

// 3. RTT downgrade and hysteresis upgrade (re-evaluation mid-session without flapping).
{
  const monitor = conn.createConnectionMonitor();
  assert.equal(monitor.tier, "fast");

  // Single moderate-slow sample (450 ms) does not instantly flip fast -> slow.
  assert.equal(conn.recordRttSample(monitor, 450), false);
  assert.equal(monitor.tier, "fast");

  // Second consecutive slow sample confirms fast -> slow.
  assert.equal(conn.recordRttSample(monitor, 480), true);
  assert.equal(monitor.tier, "slow");
  assert.equal(conn.shouldAvoidWasmSolo(monitor.tier, false), true);
  assert.equal(conn.shouldDegradeVisuals(monitor.tier), false);

  // Sudden GPRS spike (>= 900 ms) downgrades immediately to very-slow.
  assert.equal(conn.recordRttSample(monitor, 1200), true);
  assert.equal(monitor.tier, "very-slow");

  // Single fast sample must NOT flap back up.
  assert.equal(conn.recordRttSample(monitor, 80), false);
  assert.equal(monitor.tier, "very-slow");

  // Sustained fast samples step up gradually (very-slow -> slow -> fast).
  let reachedSlow = false;
  let reachedFast = false;
  for (let i = 0; i < 12; i++) {
    conn.recordRttSample(monitor, 60);
    if (monitor.tier === "slow") reachedSlow = true;
    if (monitor.tier === "fast") reachedFast = true;
  }
  assert.equal(reachedSlow, true, "must step through slow before fast");
  assert.equal(reachedFast, true, "must recover to fast after sustained good RTT");
}

// 4. Cached/tiny ResourceTiming transfers (transferSize 0 or <1KB or <20ms) are ignored.
{
  const monitor = conn.createConnectionMonitor({ effectiveType: "3g" });
  assert.equal(conn.recordTransferSample(monitor, 0, 5), false);
  assert.equal(conn.recordTransferSample(monitor, 500, 100), false);
  assert.equal(conn.recordTransferSample(monitor, 50_000, 5), false);
  assert.equal(monitor.tier, "slow");
}

// 5. Passive hint mid-session: sudden downgrade to 2g applies immediately.
{
  const monitor = conn.createConnectionMonitor();
  conn.recordRttSample(monitor, 50);
  assert.equal(monitor.tier, "fast");
  assert.equal(conn.applyPassiveHint(monitor, { effectiveType: "slow-2g" }), true);
  assert.equal(monitor.tier, "very-slow");
}

// 6. Adaptive polling delays and bounded backoff.
{
  const fast = conn.pollDelaysForTier("fast");
  const slow = conn.pollDelaysForTier("slow");
  const verySlow = conn.pollDelaysForTier("very-slow");

  assert.ok(fast.onlineActiveMs < slow.onlineActiveMs && slow.onlineActiveMs < verySlow.onlineActiveMs);
  assert.ok(fast.offlineCpuMs < slow.offlineCpuMs && slow.offlineCpuMs < verySlow.offlineCpuMs);
  assert.ok(verySlow.queueMs <= 5000, "queue poll must remain well inside the 30s server heartbeat TTL");
  assert.equal(verySlow.queueCountsMs, 0, "very-slow pauses non-essential setup queue counts polling");

  const b1 = conn.pollRetryBackoffMs("very-slow", 1);
  const b2 = conn.pollRetryBackoffMs("very-slow", 2);
  const b10 = conn.pollRetryBackoffMs("very-slow", 10);
  assert.ok(b2 > b1);
  assert.equal(b10, 30_000, "non-queue backoff must be capped at 30s");

  // Queue heartbeat backoff MUST stay well below the 30s server queueHeartbeatTTL.
  for (const tier of ["fast", "slow", "very-slow"]) {
    const q1 = conn.queueRetryBackoffMs(tier, 1);
    const q10 = conn.queueRetryBackoffMs(tier, 10);
    assert.ok(q1 >= 1500 && q1 <= conn.QUEUE_HEARTBEAT_BACKOFF_CAP_MS);
    assert.equal(q10, conn.QUEUE_HEARTBEAT_BACKOFF_CAP_MS, `queue backoff for ${tier} must cap at 6s`);
  }

  // Per-request timeout scales by tier so NAT blackholes cannot wedge the UI.
  assert.equal(conn.requestTimeoutForTier("fast"), 15_000);
  assert.equal(conn.requestTimeoutForTier("slow"), 25_000);
  assert.equal(conn.requestTimeoutForTier("very-slow"), 35_000);
  assert.equal(conn.SETUP_REPROBE_MS, 45_000);
  assert.equal(conn.PING_TIMEOUT_MS, 10_000);
}

// 7. Regression: still-slow raw samples must NEVER count as recovery while EWMA is warming up.
{
  const monitor = conn.createConnectionMonitor();
  // Seed low EWMA on fast link.
  conn.recordRttSample(monitor, 50);
  assert.equal(monitor.tier, "fast");
  // Two 360ms samples (>= 350ms slow threshold) downgrade fast -> slow while EWMA is still < 350ms.
  conn.recordRttSample(monitor, 360);
  conn.recordRttSample(monitor, 360);
  assert.equal(monitor.tier, "slow");
  // Continued 360ms samples must stay in slow and never accumulate recovery credit.
  for (let i = 0; i < 6; i++) {
    conn.recordRttSample(monitor, 360);
    assert.equal(monitor.tier, "slow", `iteration ${i}: slow sample must not trigger upgrade`);
    assert.equal(monitor.consecutiveBetter, 0, `iteration ${i}: slow sample must not increment consecutiveBetter`);
  }
}

// 8. Solo server-to-WASM fallback policy (Blocker 2).
{
  assert.equal(conn.shouldFallbackSoloToWasm({ networkFailure: true }), true);
  assert.equal(conn.shouldFallbackSoloToWasm({ httpStatus: 502 }), true);
  assert.equal(conn.shouldFallbackSoloToWasm({ httpStatus: 503, errorCode: "session_limit_reached" }), true);
  assert.equal(conn.shouldFallbackSoloToWasm({ errorCode: "session_limit_reached" }), true);
  // Client validation errors must stay surfaced instead of silently falling back.
  assert.equal(conn.shouldFallbackSoloToWasm({ httpStatus: 400, errorCode: "invalid_variant" }), false);
  assert.equal(conn.shouldFallbackSoloToWasm({ httpStatus: 422, errorCode: "start_game_failed" }), false);
}

// 9. Lightweight 2G badge & recovery-to-standard notice UX state machine.
{
  const ux = conn.createNetModeUXState("fast");
  assert.equal(ux.show2GBadge, false);
  assert.equal(conn.activeNetModeNotice(ux, 1000), "none");

  // Brief dip into "slow" (3G) and back to "fast" never flashes 2G badge or restored toast.
  assert.deepEqual(conn.syncNetModeUX(ux, "slow", 1000), { changed: false, entered2G: false, restoredStandard: false });
  assert.deepEqual(conn.syncNetModeUX(ux, "fast", 2000), { changed: false, entered2G: false, restoredStandard: false });
  assert.equal(conn.activeNetModeNotice(ux, 2000), "none");

  // Entering very-slow activates the persistent "Modo 2G" badge.
  const enter = conn.syncNetModeUX(ux, "very-slow", 3000);
  assert.equal(enter.changed, true);
  assert.equal(enter.entered2G, true);
  assert.equal(enter.restoredStandard, false);
  assert.equal(ux.show2GBadge, true);

  // Stepping up very-slow -> slow hides the 2G badge but remembers 2G was active.
  const mid = conn.syncNetModeUX(ux, "slow", 4000);
  assert.equal(mid.changed, true);
  assert.equal(mid.restoredStandard, false);
  assert.equal(ux.show2GBadge, false);
  assert.equal(conn.activeNetModeNotice(ux, 4000), "none");

  // Reaching fast (standard mode) emits the brief recovery notice.
  const restored = conn.syncNetModeUX(ux, "fast", 5000);
  assert.equal(restored.changed, true);
  assert.equal(restored.restoredStandard, true);
  assert.equal(conn.activeNetModeNotice(ux, 5000), "restored_standard");
  assert.equal(conn.activeNetModeNotice(ux, 5000 + conn.NET_MODE_RESTORED_NOTICE_MS - 1), "restored_standard");

  // Notice expires cleanly after NET_MODE_RESTORED_NOTICE_MS.
  assert.equal(conn.activeNetModeNotice(ux, 5000 + conn.NET_MODE_RESTORED_NOTICE_MS), "none");
  assert.equal(conn.expireNetModeNotice(ux, 5000 + conn.NET_MODE_RESTORED_NOTICE_MS), true);
  assert.equal(conn.expireNetModeNotice(ux, 5000 + conn.NET_MODE_RESTORED_NOTICE_MS + 100), false);

  // If connection degrades back to 2G while notice is active, notice clears immediately.
  conn.syncNetModeUX(ux, "very-slow", 12_000);
  conn.syncNetModeUX(ux, "fast", 13_000);
  assert.equal(conn.activeNetModeNotice(ux, 13_500), "restored_standard");
  const backTo2G = conn.syncNetModeUX(ux, "very-slow", 14_000);
  assert.equal(backTo2G.entered2G, true);
  assert.equal(ux.show2GBadge, true);
  assert.equal(conn.activeNetModeNotice(ux, 14_000), "none");
}

console.log("connection tests passed");
