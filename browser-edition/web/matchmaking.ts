// Pure public-matchmaking ("jogar online público") display logic.
//
// Kept free of DOM/state so scripts/test-matchmaking.mjs can bundle and
// exercise it directly (same pattern as variant.ts). The Go API owns the
// queue itself — pairing, heartbeat expiry, soft timeout — this module
// only normalizes its "queue" payload and folds it into the waiting
// screen's local state.

import type { GameVariant, PublicQueueSnapshot } from "./types";
import { normalizeVariant } from "./variant";

/** How often the waiting screen polls publicQueueStatus (also the heartbeat). */
export const QUEUE_POLL_MS = 1000;

/** Local waiting-screen state; null means "not in the public queue flow". */
export interface QueueUIState {
  /**
   * waiting: in queue (timedOut flags the soft-timeout fallbacks).
   * failed: the server could not form the table after its retries.
   * expired: we were waiting but the server no longer has the entry
   * (heartbeat expiry after the tab was hidden/closed, or removal).
   */
  phase: "waiting" | "failed" | "expired";
  variant: GameVariant;
  numPlayers: 2 | 4;
  position: number;
  waitingCount: number;
  waitedSeconds: number;
  softTimeoutSeconds: number;
  timedOut: boolean;
  error: string;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function numberOr(raw: unknown, fallback: number): number {
  return typeof raw === "number" && Number.isFinite(raw) ? raw : fallback;
}

/** Normalizes the API's "queue" object; undefined when absent/malformed. */
export function normalizeQueueSnapshot(raw: unknown): PublicQueueSnapshot | undefined {
  if (!isRecord(raw)) {
    return undefined;
  }
  const status = raw.status;
  if (status !== "waiting" && status !== "matched" && status !== "failed" && status !== "none") {
    return undefined;
  }
  return {
    status,
    variant: raw.variant === undefined ? undefined : normalizeVariant(raw.variant),
    numPlayers: raw.numPlayers === 4 ? 4 : raw.numPlayers === 2 ? 2 : undefined,
    position: numberOr(raw.position, 0) || undefined,
    waitingCount: numberOr(raw.waitingCount, 0) || undefined,
    waitedSeconds: numberOr(raw.waitedSeconds, 0),
    softTimeoutSeconds: numberOr(raw.softTimeoutSeconds, 0) || undefined,
    timedOut: raw.timedOut === true,
    seat: typeof raw.seat === "number" && Number.isFinite(raw.seat) ? raw.seat : undefined,
    role: typeof raw.role === "string" ? raw.role : undefined,
    error_code: typeof raw.error_code === "string" ? raw.error_code : undefined,
    error: typeof raw.error === "string" ? raw.error : undefined,
  };
}

/**
 * Folds a server queue snapshot into the local waiting-screen state.
 *
 * - waiting/failed replace the state with the server's numbers.
 * - matched clears it: the bundle in the same response already carries
 *   the lobby/match, and the normal lobby -> table drag takes over.
 * - none while we believed we were waiting means the entry expired
 *   server-side; keep the variant/size so the screen can offer rejoining
 *   the same queue plus the CPU/invite fallbacks. None with no local
 *   state (fresh load, after cancel) stays null.
 */
export function nextQueueUIState(
  previous: QueueUIState | null,
  snapshot: PublicQueueSnapshot | undefined,
): QueueUIState | null {
  if (!snapshot) {
    return previous;
  }
  switch (snapshot.status) {
    case "waiting":
      return {
        phase: "waiting",
        variant: snapshot.variant ?? previous?.variant ?? "paulista",
        numPlayers: snapshot.numPlayers === 4 ? 4 : 2,
        position: snapshot.position ?? 0,
        waitingCount: snapshot.waitingCount ?? 0,
        waitedSeconds: snapshot.waitedSeconds ?? 0,
        softTimeoutSeconds: snapshot.softTimeoutSeconds ?? 0,
        timedOut: snapshot.timedOut === true,
        error: "",
      };
    case "failed":
      return {
        phase: "failed",
        variant: snapshot.variant ?? previous?.variant ?? "paulista",
        numPlayers: snapshot.numPlayers === 4 ? 4 : 2,
        position: 0,
        waitingCount: 0,
        waitedSeconds: previous?.waitedSeconds ?? 0,
        softTimeoutSeconds: snapshot.softTimeoutSeconds ?? previous?.softTimeoutSeconds ?? 0,
        timedOut: false,
        error: snapshot.error || "",
      };
    case "matched":
      return null;
    case "none":
      if (previous?.phase === "waiting") {
        return { ...previous, phase: "expired", timedOut: false, error: "" };
      }
      return previous?.phase === "failed" || previous?.phase === "expired" ? previous : null;
  }
}

/** "0:07", "1:35", "12:03" for the waiting clock. */
export function formatWaited(totalSeconds: number): string {
  const seconds = Math.max(0, Math.floor(totalSeconds));
  const minutes = Math.floor(seconds / 60);
  const rest = seconds % 60;
  return `${minutes}:${String(rest).padStart(2, "0")}`;
}
