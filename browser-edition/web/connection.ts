// Automatic, transparent connection-quality detection and adaptation policy.
//
// Kept pure and DOM-free so scripts/test-connection.mjs can exercise every
// state transition directly in Node (same pattern as boot-progress.ts and
// matchmaking.ts). Works identically on Safari/iOS (where navigator.connection
// does not exist) by combining:
//   1. Passive NetworkInformation hints when available (Chromium/Android).
//   2. Passive transfer-rate samples from PerformanceResourceTiming (zero extra bytes).
//   3. Passive RTT samples from real /api/* calls + lightweight GET /api/ping probes.
//
// No user-facing knobs or prompts: adaptation is automatic and reversible with
// hysteresis so flapping cellular links do not thrash.

export type ConnectionTier = "fast" | "slow" | "very-slow";

export interface ConnectionHint {
  effectiveType?: string;
  saveData?: boolean;
  rtt?: number;
  downlink?: number;
}

export interface ConnectionSample {
  rttMs?: number;
  bytesPerSec?: number;
  hint?: ConnectionHint;
}

export interface PollDelays {
  onlineActiveMs: number;
  onlineIdleMs: number;
  offlineCpuMs: number;
  queueMs: number;
  /** 0 pauses non-essential setup queue-counts polling while on very-slow links. */
  queueCountsMs: number;
}

export interface ConnectionMonitor {
  tier: ConnectionTier;
  ewmaRttMs: number | null;
  lastBytesPerSec: number | null;
  hint: ConnectionHint;
  rttSamples: number;
  consecutiveBetter: number;
  consecutiveSlow: number;
}

export const RTT_SLOW_MS = 350;
export const RTT_VERY_SLOW_MS = 900;

/** 50 KB/s (~400 kbps) separates fast broadband/4G from weak 3G/EDGE. */
export const THROUGHPUT_SLOW_BPS = 50_000;
/** 12 KB/s (~96 kbps) separates EDGE/3G from GPRS/2G. */
export const THROUGHPUT_VERY_SLOW_BPS = 12_000;

/** Consecutive faster samples required to promote a tier (prevents flapping). */
export const UPGRADE_CONFIRM_SAMPLES = 3;
/** Consecutive slow samples required before downgrading from fast -> slow. */
export const SLOW_DOWNGRADE_SAMPLES = 2;

/** Interval to probe /api/ping while idle on setup in very-slow so silent network recovery is detected. */
export const SETUP_REPROBE_MS = 45_000;
/** Timeout for the lightweight /api/ping probe so a blackholed socket never wedges probing. */
export const PING_TIMEOUT_MS = 10_000;
/** Max retry backoff while waiting in the public queue (well below the 30s server queueHeartbeatTTL). */
export const QUEUE_HEARTBEAT_BACKOFF_CAP_MS = 6_000;
/** Duration of the ephemeral toast shown when connection improves from 2G back to standard mode. */
export const NET_MODE_RESTORED_NOTICE_MS = 5_000;

export type NetModeNoticeKind = "none" | "restored_standard";

export interface NetModeUXState {
  show2GBadge: boolean;
  entered2GMode: boolean;
  noticeKind: NetModeNoticeKind;
  noticeUntil: number;
  noticeSeq: number;
}

const EWMA_ALPHA = 0.35;

export function tierSeverity(tier: ConnectionTier): number {
  switch (tier) {
    case "fast":
      return 0;
    case "slow":
      return 1;
    case "very-slow":
      return 2;
  }
}

function worseTier(a: ConnectionTier, b: ConnectionTier): ConnectionTier {
  return tierSeverity(a) >= tierSeverity(b) ? a : b;
}

function classifyHint(hint?: ConnectionHint): ConnectionTier {
  if (!hint) {
    return "fast";
  }
  let tier: ConnectionTier = "fast";
  const et = (hint.effectiveType || "").toLowerCase().trim();
  if (et === "slow-2g" || et === "2g") {
    tier = worseTier(tier, "very-slow");
  } else if (et === "3g") {
    tier = worseTier(tier, "slow");
  }
  if (hint.saveData) {
    tier = worseTier(tier, "slow");
  }
  if (typeof hint.rtt === "number" && Number.isFinite(hint.rtt) && hint.rtt > 0) {
    if (hint.rtt >= RTT_VERY_SLOW_MS) {
      tier = worseTier(tier, "very-slow");
    } else if (hint.rtt >= RTT_SLOW_MS) {
      tier = worseTier(tier, "slow");
    }
  }
  if (typeof hint.downlink === "number" && Number.isFinite(hint.downlink) && hint.downlink > 0) {
    // navigator.connection.downlink is in Mbps -> bytes/sec = Mbps * 125_000.
    const bps = hint.downlink * 125_000;
    if (bps < THROUGHPUT_VERY_SLOW_BPS) {
      tier = worseTier(tier, "very-slow");
    } else if (bps < THROUGHPUT_SLOW_BPS) {
      tier = worseTier(tier, "slow");
    }
  }
  return tier;
}

export function classifyConnectionSample(sample: ConnectionSample): ConnectionTier {
  let tier = classifyHint(sample.hint);
  if (typeof sample.rttMs === "number" && Number.isFinite(sample.rttMs) && sample.rttMs >= 0) {
    if (sample.rttMs >= RTT_VERY_SLOW_MS) {
      tier = worseTier(tier, "very-slow");
    } else if (sample.rttMs >= RTT_SLOW_MS) {
      tier = worseTier(tier, "slow");
    }
  }
  if (typeof sample.bytesPerSec === "number" && Number.isFinite(sample.bytesPerSec) && sample.bytesPerSec > 0) {
    if (sample.bytesPerSec < THROUGHPUT_VERY_SLOW_BPS) {
      tier = worseTier(tier, "very-slow");
    } else if (sample.bytesPerSec < THROUGHPUT_SLOW_BPS) {
      tier = worseTier(tier, "slow");
    }
  }
  return tier;
}

export function createConnectionMonitor(initialHint?: ConnectionHint): ConnectionMonitor {
  const hint: ConnectionHint = initialHint ? { ...initialHint } : {};
  return {
    tier: classifyHint(hint),
    ewmaRttMs: null,
    lastBytesPerSec: null,
    hint,
    rttSamples: 0,
    consecutiveBetter: 0,
    consecutiveSlow: 0,
  };
}

function stepUpOneTier(tier: ConnectionTier): ConnectionTier {
  if (tier === "very-slow") {
    return "slow";
  }
  return "fast";
}

function reconcileTier(monitor: ConnectionMonitor, measured: ConnectionTier, immediateSlow: boolean): boolean {
  const prev = monitor.tier;
  const floorTier = classifyHint(monitor.hint);
  const target = worseTier(measured, floorTier);
  const targetSev = tierSeverity(target);
  const currentSev = tierSeverity(monitor.tier);

  if (targetSev > currentSev) {
    monitor.consecutiveBetter = 0;
    if (target === "very-slow" || immediateSlow) {
      monitor.tier = target;
      monitor.consecutiveSlow = 0;
    } else {
      monitor.consecutiveSlow += 1;
      if (monitor.consecutiveSlow >= SLOW_DOWNGRADE_SAMPLES) {
        monitor.tier = target;
        monitor.consecutiveSlow = 0;
      }
    }
  } else if (targetSev < currentSev) {
    monitor.consecutiveSlow = 0;
    monitor.consecutiveBetter += 1;
    if (monitor.consecutiveBetter >= UPGRADE_CONFIRM_SAMPLES) {
      monitor.tier = stepUpOneTier(monitor.tier);
      if (tierSeverity(monitor.tier) < tierSeverity(floorTier)) {
        monitor.tier = floorTier;
      }
      monitor.consecutiveBetter = 0;
    }
  } else {
    monitor.consecutiveBetter = 0;
    monitor.consecutiveSlow = 0;
  }

  return monitor.tier !== prev;
}

/**
 * Applies a fresh NetworkInformation hint (e.g. from navigator.connection
 * "change" event). Downgrades take effect immediately; upgrades still wait for
 * measured samples if the monitor has observed slow traffic.
 */
export function applyPassiveHint(monitor: ConnectionMonitor, hint: ConnectionHint): boolean {
  monitor.hint = { ...hint };
  const hintTier = classifyHint(monitor.hint);
  if (tierSeverity(hintTier) > tierSeverity(monitor.tier)) {
    monitor.tier = hintTier;
    monitor.consecutiveBetter = 0;
    monitor.consecutiveSlow = 0;
    return true;
  }
  if (monitor.rttSamples === 0 && monitor.lastBytesPerSec === null && hintTier !== monitor.tier) {
    monitor.tier = hintTier;
    monitor.consecutiveBetter = 0;
    monitor.consecutiveSlow = 0;
    return true;
  }
  return false;
}

/**
 * Feeds one real RTT sample (e.g. fetch duration of /api/* or /api/ping).
 * Returns true if the active ConnectionTier changed.
 */
export function recordRttSample(monitor: ConnectionMonitor, rttMs: number): boolean {
  if (!Number.isFinite(rttMs) || rttMs < 0) {
    return false;
  }
  monitor.rttSamples += 1;
  if (monitor.ewmaRttMs === null) {
    monitor.ewmaRttMs = rttMs;
  } else {
    monitor.ewmaRttMs = EWMA_ALPHA * rttMs + (1 - EWMA_ALPHA) * monitor.ewmaRttMs;
  }
  // Take the worse of the raw sample and the EWMA so:
  // - sudden GPRS spikes downgrade quickly,
  // - a still-slow raw sample can never count as a recovery sample even while
  //   the EWMA is warming up, and
  // - upgrades require both raw and smoothed RTT to be in a faster tier.
  const spikeTier = classifyConnectionSample({ rttMs });
  const ewmaTier = classifyConnectionSample({ rttMs: monitor.ewmaRttMs });
  const effective = worseTier(spikeTier, ewmaTier);
  return reconcileTier(monitor, effective, false);
}

/**
 * Feeds a completed resource transfer measurement (e.g. PerformanceResourceTiming
 * for app.js / app.css). Ignores tiny or cached (0-byte / <1ms) transfers.
 */
export function recordTransferSample(
  monitor: ConnectionMonitor,
  bytes: number,
  durationMs: number,
): boolean {
  if (!Number.isFinite(bytes) || !Number.isFinite(durationMs) || bytes < 1024 || durationMs < 20) {
    return false;
  }
  const bytesPerSec = (bytes / durationMs) * 1000;
  monitor.lastBytesPerSec = bytesPerSec;
  const measured = classifyConnectionSample({ bytesPerSec });
  return reconcileTier(monitor, measured, true);
}

export function pollDelaysForTier(tier: ConnectionTier): PollDelays {
  switch (tier) {
    case "very-slow":
      return {
        onlineActiveMs: 4000,
        onlineIdleMs: 7500,
        offlineCpuMs: 1500,
        queueMs: 5000,
        queueCountsMs: 0,
      };
    case "slow":
      return {
        onlineActiveMs: 2200,
        onlineIdleMs: 4500,
        offlineCpuMs: 900,
        queueMs: 2500,
        queueCountsMs: 12000,
      };
    case "fast":
    default:
      return {
        onlineActiveMs: 900,
        onlineIdleMs: 2000,
        offlineCpuMs: 420,
        queueMs: 1000,
        queueCountsMs: 4000,
      };
  }
}

export function bootTimeoutForTier(tier: ConnectionTier): number {
  switch (tier) {
    case "very-slow":
      return 45_000;
    case "slow":
      return 30_000;
    case "fast":
    default:
      return 15_000;
  }
}

/** Per-request fetch timeout so carrier NAT blackholes cannot freeze gameplay or busy buttons. */
export function requestTimeoutForTier(tier: ConnectionTier): number {
  switch (tier) {
    case "very-slow":
      return 35_000;
    case "slow":
      return 25_000;
    case "fast":
    default:
      return 15_000;
  }
}

/**
 * Prefers server-side solo (/api/startGame) across ALL connection tiers so
 * first-time visitors never download the ~3.5 MB truco.wasm unless the API is
 * unreachable/offline. If WASM is already loaded in memory (e.g. from a prior
 * offline fallback), keep using it.
 */
export function shouldAvoidWasmSolo(_tier: ConnectionTier, wasmAlreadyLoaded: boolean): boolean {
  return !wasmAlreadyLoaded;
}

/**
 * Decides whether a failed server-side startGame on a slow connection should
 * automatically fall back to the local WASM engine. Network/timeout failures,
 * 5xx responses, and session capacity limits fall back; client validation
 * errors (e.g. 400 invalid_variant) stay surfaced directly.
 */
export function shouldFallbackSoloToWasm(options: {
  networkFailure?: boolean;
  httpStatus?: number;
  errorCode?: string;
}): boolean {
  if (options.networkFailure) {
    return true;
  }
  if (typeof options.httpStatus === "number" && options.httpStatus >= 500) {
    return true;
  }
  return options.errorCode === "session_limit_reached";
}

/** Disables decorative confetti, shake, blur, and heavy transitions on 2G/GPRS. */
export function shouldDegradeVisuals(tier: ConnectionTier): boolean {
  return tier === "very-slow";
}

/** Falls back to system fonts so the browser skips downloading .woff2 files. */
export function shouldDeferFonts(tier: ConnectionTier): boolean {
  return tier !== "fast";
}

/** Bounded exponential backoff for transient match/setup poll failures (carrier NAT drops). */
export function pollRetryBackoffMs(tier: ConnectionTier, consecutiveFailures: number): number {
  const n = Math.max(1, Math.floor(consecutiveFailures));
  const base = tier === "very-slow" ? 4000 : tier === "slow" ? 2500 : 1500;
  const cap = tier === "very-slow" ? 30_000 : tier === "slow" ? 20_000 : 12_000;
  return Math.min(cap, base * Math.pow(2, Math.min(n - 1, 4)));
}

/**
 * Bounded retry backoff while waiting in the public matchmaking queue.
 * Strictly capped well below the 30s server queueHeartbeatTTL so transient
 * drops never cause the client to self-expire from the queue.
 */
export function queueRetryBackoffMs(tier: ConnectionTier, consecutiveFailures: number): number {
  const n = Math.max(1, Math.floor(consecutiveFailures));
  const base = tier === "very-slow" ? 3500 : tier === "slow" ? 2500 : 1500;
  return Math.min(QUEUE_HEARTBEAT_BACKOFF_CAP_MS, base + (n - 1) * 1500);
}

interface NavigatorConnectionLike {
  effectiveType?: string;
  saveData?: boolean;
  rtt?: number;
  downlink?: number;
}

interface NavigatorLike {
  connection?: NavigatorConnectionLike;
  mozConnection?: NavigatorConnectionLike;
  webkitConnection?: NavigatorConnectionLike;
}

export function readNavigatorConnectionHint(nav?: NavigatorLike | null): ConnectionHint {
  if (!nav) {
    return {};
  }
  const conn = nav.connection || nav.mozConnection || nav.webkitConnection;
  if (!conn) {
    return {};
  }
  return {
    effectiveType: typeof conn.effectiveType === "string" ? conn.effectiveType : undefined,
    saveData: typeof conn.saveData === "boolean" ? conn.saveData : undefined,
    rtt: typeof conn.rtt === "number" ? conn.rtt : undefined,
    downlink: typeof conn.downlink === "number" ? conn.downlink : undefined,
  };
}

export function is2GMode(tier: ConnectionTier): boolean {
  return tier === "very-slow";
}

export function createNetModeUXState(initialTier: ConnectionTier): NetModeUXState {
  const active2G = is2GMode(initialTier);
  return {
    show2GBadge: active2G,
    entered2GMode: active2G,
    noticeKind: "none",
    noticeUntil: 0,
    noticeSeq: 0,
  };
}

/**
 * Updates lightweight UI/UX indicators for 2G mode and recovery to standard
 * mode. Never exposes user controls: purely observational status.
 */
export function syncNetModeUX(
  ux: NetModeUXState,
  tier: ConnectionTier,
  nowMs: number,
): { changed: boolean; entered2G: boolean; restoredStandard: boolean } {
  if (is2GMode(tier)) {
    const was2G = ux.show2GBadge;
    const hadNotice = ux.noticeKind !== "none";
    ux.show2GBadge = true;
    ux.entered2GMode = true;
    ux.noticeKind = "none";
    ux.noticeUntil = 0;
    return { changed: !was2G || hadNotice, entered2G: !was2G, restoredStandard: false };
  }

  const was2G = ux.show2GBadge;
  ux.show2GBadge = false;
  if (tier === "fast" && ux.entered2GMode) {
    ux.entered2GMode = false;
    ux.noticeKind = "restored_standard";
    ux.noticeUntil = nowMs + NET_MODE_RESTORED_NOTICE_MS;
    ux.noticeSeq += 1;
    return { changed: true, entered2G: false, restoredStandard: true };
  }
  return { changed: was2G, entered2G: false, restoredStandard: false };
}

export function activeNetModeNotice(ux: NetModeUXState, nowMs: number): NetModeNoticeKind {
  if (ux.noticeKind !== "none" && ux.noticeUntil > nowMs) {
    return ux.noticeKind;
  }
  return "none";
}

export function expireNetModeNotice(ux: NetModeUXState, nowMs: number): boolean {
  if (ux.noticeKind !== "none" && ux.noticeUntil <= nowMs) {
    ux.noticeKind = "none";
    ux.noticeUntil = 0;
    return true;
  }
  return false;
}
