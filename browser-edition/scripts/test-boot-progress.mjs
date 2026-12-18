// Unit tests for web/boot-progress.ts stage transitions.
// Bundles the TS module with esbuild into a temp file and exercises the
// pure state machine: no browser, no fake timers driving progress.
import assert from "node:assert/strict";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import * as esbuild from "esbuild";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const outfile = path.join(mkdtempSync(path.join(tmpdir(), "boot-progress-")), "boot-progress.mjs");
await esbuild.build({
  entryPoints: [path.join(__dirname, "..", "web", "boot-progress.ts")],
  bundle: true,
  format: "esm",
  outfile,
});
const bp = await import(pathToFileURL(outfile).href);

// Fresh visitor: download owns half the bar, percent only moves on real work.
{
  const progress = bp.createBootProgress({ hasSession: false });
  assert.equal(bp.bootPercent(progress), 0);
  bp.setBootStageFraction(progress, "download", 0.5);
  assert.equal(bp.bootPercent(progress), 25);
  // Fraction never goes backwards.
  bp.setBootStageFraction(progress, "download", 0.2);
  assert.equal(bp.bootPercent(progress), 25);
  bp.markBootStageDone(progress, "download");
  assert.equal(bp.bootPercent(progress), 50);
  assert.equal(bp.currentBootStage(progress), "connect");
  bp.markBootStageActive(progress, "connect");
  assert.equal(bp.bootPercent(progress), 50, "active stage earns nothing until it resolves");
  bp.markBootStageDone(progress, "connect");
  assert.equal(bp.bootPercent(progress), 70);
  bp.markBootStageDone(progress, "session");
  assert.equal(bp.bootPercent(progress), 80);
  bp.markBootStageDone(progress, "table");
  assert.equal(bp.bootPercent(progress), 100);
}

// Returning visitor: connect/session are skipped and leave the denominator,
// so the bar can still reach 100% with download + table only.
{
  const progress = bp.createBootProgress({ hasSession: true });
  assert.equal(bp.bootStageStatus(progress, "connect"), "skipped");
  assert.equal(bp.bootStageStatus(progress, "session"), "skipped");
  bp.markBootStageDone(progress, "download");
  assert.equal(bp.bootPercent(progress), 71); // 50 / (50 + 20)
  assert.equal(bp.currentBootStage(progress), "table");
  bp.markBootStageDone(progress, "table");
  assert.equal(bp.bootPercent(progress), 100);
}

// runBootStage marks done/failed from the real promise outcome.
{
  const progress = bp.createBootProgress({ hasSession: false });
  const value = await bp.runBootStage(progress, "connect", async () => 42);
  assert.equal(value, 42);
  assert.equal(bp.bootStageStatus(progress, "connect"), "done");

  await assert.rejects(
    bp.runBootStage(progress, "session", async () => {
      throw new Error("boom");
    }),
    /boom/,
  );
  assert.equal(bp.bootStageStatus(progress, "session"), "failed");
  assert.equal(progress.failedStage, "session");
  assert.equal(progress.error, "boom");
  assert.equal(bp.currentBootStage(progress), "session");
}

// A stage that never resolves fails with a timeout instead of spinning.
{
  const progress = bp.createBootProgress({ hasSession: false });
  await assert.rejects(
    bp.runBootStage(progress, "table", () => new Promise(() => {}), { timeoutMs: 20 }),
    (error) => error instanceof bp.BootStageTimeoutError && error.stageId === "table",
  );
  assert.equal(bp.bootStageStatus(progress, "table"), "failed");
}

// Skipped stages run their work without touching the bar.
{
  const progress = bp.createBootProgress({ hasSession: true });
  let ran = false;
  await bp.runBootStage(progress, "connect", async () => {
    ran = true;
  });
  assert.equal(ran, true);
  assert.equal(bp.bootStageStatus(progress, "connect"), "skipped");
}

console.log("boot-progress tests passed");
