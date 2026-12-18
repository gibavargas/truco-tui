// Real boot progress for the browser edition.
//
// Every percentage point comes from a finished unit of work: bytes of the
// JS/CSS bundle that actually arrived, or an API round-trip that actually
// resolved. There is no timer-driven "fake" advancement anywhere in here.

export type BootStageId = "download" | "connect" | "session" | "table";
export type BootStageStatus = "pending" | "active" | "done" | "skipped" | "failed";

export interface BootStage {
  id: BootStageId;
  /** Share of the overall bar, in points out of 100 before skips. */
  weight: number;
  status: BootStageStatus;
  /** 0..1 partial completion inside the stage (download bytes). */
  fraction: number;
}

export interface BootProgress {
  stages: BootStage[];
  failedStage: BootStageId | null;
  error: string;
}

// Download dominates on slow connections (the bundle is by far the biggest
// payload), so it owns half the bar. The three API round-trips split the rest.
export const BOOT_STAGE_WEIGHTS: Record<BootStageId, number> = {
  download: 50,
  connect: 20,
  session: 10,
  table: 20,
};

export const BOOT_STAGE_TIMEOUT_MS = 15_000;

export function createBootProgress(options: { hasSession: boolean }): BootProgress {
  const stages: BootStage[] = (Object.keys(BOOT_STAGE_WEIGHTS) as BootStageId[]).map((id) => ({
    id,
    weight: BOOT_STAGE_WEIGHTS[id],
    // A returning visitor already has a session: createSession/setLocale
    // will not run, so those stages start out skipped instead of pretending
    // to do work.
    status: options.hasSession && (id === "connect" || id === "session") ? "skipped" : "pending",
    fraction: 0,
  }));
  return { stages, failedStage: null, error: "" };
}

function stage(progress: BootProgress, id: BootStageId): BootStage {
  const found = progress.stages.find((entry) => entry.id === id);
  if (!found) {
    throw new Error(`unknown boot stage: ${id}`);
  }
  return found;
}

export function bootStageStatus(progress: BootProgress, id: BootStageId): BootStageStatus {
  return stage(progress, id).status;
}

export function markBootStageActive(progress: BootProgress, id: BootStageId): void {
  const entry = stage(progress, id);
  if (entry.status === "pending") {
    entry.status = "active";
  }
}

export function markBootStageDone(progress: BootProgress, id: BootStageId): void {
  const entry = stage(progress, id);
  entry.status = "done";
  entry.fraction = 1;
}

export function markBootStageSkipped(progress: BootProgress, id: BootStageId): void {
  const entry = stage(progress, id);
  if (entry.status === "pending" || entry.status === "active") {
    entry.status = "skipped";
    entry.fraction = 0;
  }
}

export function markBootStageFailed(progress: BootProgress, id: BootStageId, error: string): void {
  const entry = stage(progress, id);
  entry.status = "failed";
  progress.failedStage = id;
  progress.error = error;
}

/** Partial progress inside a stage, e.g. downloaded bundle bytes / total. */
export function setBootStageFraction(progress: BootProgress, id: BootStageId, fraction: number): void {
  const entry = stage(progress, id);
  if (entry.status === "done" || entry.status === "skipped" || entry.status === "failed") {
    return;
  }
  entry.status = "active";
  entry.fraction = Math.min(1, Math.max(entry.fraction, fraction));
}

/**
 * Overall percent: weighted sum of finished work over the weight of the
 * stages that actually run (skipped stages leave the denominator, so a
 * returning visitor is not stuck below 100%). Floored, and only reaches
 * 100 when every non-skipped stage is done.
 */
export function bootPercent(progress: BootProgress): number {
  let totalWeight = 0;
  let earned = 0;
  let allDone = true;
  for (const entry of progress.stages) {
    if (entry.status === "skipped") {
      continue;
    }
    totalWeight += entry.weight;
    if (entry.status === "done") {
      earned += entry.weight;
    } else {
      allDone = false;
      earned += entry.weight * entry.fraction;
    }
  }
  if (totalWeight === 0) {
    return 100;
  }
  if (allDone) {
    return 100;
  }
  return Math.min(99, Math.floor((earned / totalWeight) * 100));
}

export function currentBootStage(progress: BootProgress): BootStageId {
  if (progress.failedStage) {
    return progress.failedStage;
  }
  const active = progress.stages.find((entry) => entry.status === "active");
  if (active) {
    return active.id;
  }
  const pending = progress.stages.find((entry) => entry.status === "pending");
  return pending ? pending.id : "table";
}

export class BootStageTimeoutError extends Error {
  readonly stageId: BootStageId;
  constructor(stageId: BootStageId) {
    super(`boot stage timed out: ${stageId}`);
    this.name = "BootStageTimeoutError";
    this.stageId = stageId;
  }
}

/**
 * Runs one boot stage, marking it active/done/failed from the real promise
 * outcome. A stage that takes longer than the timeout is reported as failed
 * so the UI can offer a retry instead of spinning forever; the underlying
 * request is not cancelled, but a retry re-runs the boot from a clean state.
 */
export async function runBootStage<T>(
  progress: BootProgress,
  id: BootStageId,
  work: () => Promise<T>,
  options?: { timeoutMs?: number; onChange?: () => void },
): Promise<T> {
  if (bootStageStatus(progress, id) === "skipped") {
    return work();
  }
  markBootStageActive(progress, id);
  options?.onChange?.();
  const timeoutMs = options?.timeoutMs ?? BOOT_STAGE_TIMEOUT_MS;
  let timer: ReturnType<typeof setTimeout> | undefined;
  try {
    const result = await Promise.race([
      work(),
      new Promise<never>((_resolve, reject) => {
        timer = globalThis.setTimeout(() => reject(new BootStageTimeoutError(id)), timeoutMs);
      }),
    ]);
    markBootStageDone(progress, id);
    options?.onChange?.();
    return result;
  } catch (error) {
    markBootStageFailed(progress, id, error instanceof Error ? error.message : String(error));
    options?.onChange?.();
    throw error;
  } finally {
    globalThis.clearTimeout(timer);
  }
}
