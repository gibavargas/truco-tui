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
  assert.equal(b10, 30_000, "backoff must be capped");
}

console.log("connection tests passed");
