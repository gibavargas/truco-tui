import { translate } from "./i18n";
import { renderEndOfMatchOverlay } from "./end-overlay";
import {
  bootPercent,
  createBootProgress,
  currentBootStage,
  markBootStageDone,
  runBootStage,
  type BootProgress,
  type BootStageId,
} from "./boot-progress";
import {
  activeNetModeNotice,
  applyPassiveHint,
  bootTimeoutForTier,
  createConnectionMonitor,
  createNetModeUXState,
  expireNetModeNotice,
  NET_MODE_RESTORED_NOTICE_MS,
  PING_TIMEOUT_MS,
  pollDelaysForTier,
  pollRetryBackoffMs,
  queueRetryBackoffMs,
  readNavigatorConnectionHint,
  recordRttSample,
  recordTransferSample,
  requestTimeoutForTier,
  SETUP_REPROBE_MS,
  shouldAvoidWasmSolo,
  shouldDegradeVisuals,
  shouldFallbackSoloToWasm,
  syncNetModeUX,
  type ConnectionMonitor,
  type NetModeUXState,
} from "./connection";
import { renderTutorial } from "./tutorial";
import { parseSoundPref, soundPrefValue, TableSounds } from "./sound";
import { renderPrivacy } from "./privacy";
import {
  clearResumeToken,
  createStreamController,
  loadResumeToken,
  saveResumeToken,
  type StreamController,
  type StreamStatus,
} from "./stream";
import { renderSignalPopover, signalBadgeLabel } from "./signals";
import { shareMatchCard } from "./share-card";
import {
  actualGuestRole,
  buildInviteLinkUrl,
  classifyJoinError,
  EMPTY_INVITE_META,
  parseInviteMeta,
  resolveInviteRoleConflict,
  shouldAskInviteRole,
  shouldShowInviteGate,
  type InviteMeta,
  type InviteRoleChoice,
  type InviteRoleConflict,
} from "./invite";
import {
  formatWaited,
  missingPlayersToStart,
  nextQueueUIState,
  normalizeQueueCounts,
  normalizeQueueSnapshot,
  QUEUE_POLL_MS,
  queueCountFor,
  variantTotalQueueCount,
  type QueueUIState,
} from "./matchmaking";
import {
  bundleVariant,
  cardPowerFor,
  isManilhaCard,
  isMineiro,
  MINEIRO_MANILHAS,
  nextMatchStartedSeen,
  nextStakeFor,
  normalizeVariant,
  resolveView,
  specialHandPlayStake,
  specialHandRefuseStake,
  specialHandThreshold,
  stakeLadder,
  type ViewName,
} from "./variant";
import type {
  ApiResult,
  Card,
  CPUProfile,
  GameVariant,
  LocaleCode,
  LobbySlotState,
  MatchSnapshot,
  PlayedCard,
  PublicQueueCounts,
  RuntimeEvent,
  SnapshotBundle,
  TurnTimerSnapshot,
} from "./types";

interface GoWasmRuntime {
  importObject: WebAssembly.Imports;
  run(instance: WebAssembly.Instance): Promise<void>;
}

declare global {
  interface Window {
    Go?: new () => GoWasmRuntime;
    trucoWasmReady?: boolean;
    trucoWasmInit?: () => string;
    trucoWasmDispatch?: (action: string, payload: string) => string;
    trucoWasmSnapshot?: () => string;
    trucoWasmClose?: () => string;
  }
}

/** "starting" = host started, match snapshot still in flight (see variant.ts). */
type DisplayView = ViewName | "tutorial" | "privacy" | "queue" | "invite";

interface TrickRevealState {
  seq: number;
  cards: PlayedCard[];
  winner: number;
  team: number;
  tie: boolean;
  round: number;
  manilha: string;
  variant: GameVariant;
  until: number;
  holdMatch: MatchSnapshot | null;
}

interface PendingHandBanner {
  title: string;
  sub: string;
  kind: string;
  durationMs: number;
  confettiMs: number;
  scoreAnim?: { side: "us" | "them"; from: number; to: number; delta: number };
}

interface ScoreAnimState {
  id: number;
  side: "us" | "them";
  from: number;
  to: number;
  delta: number;
  until: number;
}

interface UIFxState {
  animatedCardKeys: Set<string>;
  animatedViraKey: string;
  trucoCall: { id: number; text: string; sub: string; until: number } | null;
  lastRaiseSignal: string;
  lastMao11Key: string;
  lastMaoFerroKey: string;
  stakeAnim: { id: number; kind: "raise" | "accepted"; until: number } | null;
  callTransition: { id: number; kind: "truco" | "accepted" | "mao11" | "mao_ferro"; until: number } | null;
  turnHandoffUntil: number;
  prevTrickResults: number[];
  announcement: { id: number; title: string; sub: string; kind: string; until: number } | null;
  confetti: { id: number; strength: number; until: number } | null;
  trickReveal: TrickRevealState | null;
  pendingHandBanner: PendingHandBanner | null;
  scoreAnim: ScoreAnimState | null;
}

interface AppState {
  sessionId: string;
  localWasm: boolean;
  locale: LocaleCode;
  bundle: SnapshotBundle | null;
  events: RuntimeEvent[];
  playerName: string;
  relayURL: string;
  pendingInvite: string;
  inviteMeta: InviteMeta;
  inviteRole: InviteRoleChoice;
  inviteRoleNotice: InviteRoleConflict;
  /** User's preferred variant for solo play and tables they host (persisted). */
  variant: GameVariant;
  /** User's preferred CPU personality/difficulty preset (persisted). */
  cpuProfile: CPUProfile;
  /** Table sounds on/off (persisted; on by default, silent until a gesture). */
  soundOn: boolean;
  /** 2x2 partner signal popover open state. */
  signalPopoverOpen: boolean;
  /** Temporary visual badge for partner signal received. */
  activeSignalBadge: { seat: number; text: string; caught: boolean; until: number } | null;
  /** Read-only spectator mode state. */
  spectatorMode: boolean;
  spectatorCode: string;
  spectatorCount: number;
  /** Turn timer snapshot from public queue tables. */
  turnTimer: TurnTimerSnapshot | null;
  turnTimerReceivedAt: number;
  /** SSE stream status. */
  streamStatus: StreamStatus;
  /** Share card button feedback text. */
  shareStatus: string;
  /** Spectator link copied feedback. */
  spectatorLinkCopied: boolean;
  tutorialOpen: boolean;
  tutorialLang: LocaleCode;
  privacyOpen: boolean;
  privacyLang: LocaleCode;
  /** A match_started event arrived before the match snapshot did. */
  matchStartedSeen: boolean;
  /** Public matchmaking waiting-screen state; null outside that flow. */
  queue: QueueUIState | null;
  /** Live aggregate waiting counts per variant & format (public queue). */
  queueCounts: PublicQueueCounts | null;
  onlineTab: "public" | "host" | "join";
  offlinePlayers: 2 | 4;
  onlinePlayers: 2 | 4;
  publicPlayers: 2 | 4;
  agentMode: boolean;
  agentAutoJoinPending: boolean;
  agentAutoStartMode: "" | "offline";
  agentTab: "online" | "solo";
  agentName: string;
  agentRole: "auto" | "partner" | "opponent";
  agentSoloPlayers: 2 | 4;
  agentSetupOpen: boolean;
  openAgentPanel: boolean;
  error: string;
  busyForm: string;
  initialized: boolean;
  boot: BootProgress;
  viewSig: string;
  fxSig: string;
  lastRenderedView: DisplayView | "";
  lastMatchSig: string;
  lastMatchChangeAt: number;
  lastStateRev: string;
  drawerOpen: boolean;
  hasUnreadDrawer: boolean;
  uiFx: UIFxState;
}

const SESSION_KEY = "truco-browser-session-id";
const LOCALE_KEY = "truco-browser-locale";
const PLAYER_KEY = "truco-browser-player-name";
const RELAY_KEY = "truco-browser-relay-url";
const VARIANT_KEY = "truco-browser-variant";
const CPU_PROFILE_KEY = "truco-browser-cpu-profile";
const SOUND_KEY = "truco-browser-sound";
const EVENT_LIMIT = 50;

function normalizeCPUProfile(raw: string | null | undefined): CPUProfile {
  switch ((raw || "").trim().toLowerCase()) {
    case "prudente":
      return "prudente";
    case "malandro":
      return "malandro";
    case "mestre":
      return "mestre";
    default:
      return "equilibrado";
  }
}

function defaultRelayUrlForHost(): string {
  const host = (window.location.hostname || "").toLowerCase();
  if (host === "homoltruco.jvguidi.com.br") {
    return "https://relayhomol.jvguidi.com.br";
  }
  return "https://relaytruco.jvguidi.com.br";
}
const PERF_HUD_ENABLED = new URLSearchParams(window.location.search).get("perf") === "1";

interface ChromePerformanceMemory {
  usedJSHeapSize: number;
  totalJSHeapSize: number;
  jsHeapSizeLimit: number;
}

const rootElement = document.querySelector<HTMLElement>("#app");
if (!rootElement) {
  throw new Error("missing #app root");
}
const root: HTMLElement = rootElement;

root.innerHTML = `
  <div id="view-layer" class="page-shell"></div>
  <div id="fx-layer" class="fx-root"></div>
  <div id="sr-live-polite" class="sr-only" role="status" aria-live="polite" aria-atomic="true"></div>
  <div id="sr-live-assertive" class="sr-only" role="alert" aria-live="assertive" aria-atomic="true"></div>
`;

const viewLayer = root.querySelector<HTMLElement>("#view-layer")!;
const fxLayer = root.querySelector<HTMLElement>("#fx-layer")!;
const srLivePolite = root.querySelector<HTMLElement>("#sr-live-polite")!;
const srLiveAssertive = root.querySelector<HTMLElement>("#sr-live-assertive")!;
let lastSrPolite = "";
let lastSrAssertive = "";
let pendingFocusRestoreSelector: string | null = null;
let lastOverlayFocusKey = "";

function announceSR(message: string, assertive = false): void {
  const clean = message.trim();
  if (!clean) {
    return;
  }
  const region = assertive ? srLiveAssertive : srLivePolite;
  const last = assertive ? lastSrAssertive : lastSrPolite;
  if (clean === last) {
    return;
  }
  if (assertive) {
    lastSrAssertive = clean;
  } else {
    lastSrPolite = clean;
  }
  region.textContent = "";
  window.requestAnimationFrame(() => {
    region.textContent = clean;
  });
}

function prefersReducedMotion(): boolean {
  return Boolean(window.matchMedia?.("(prefers-reduced-motion: reduce)").matches);
}

const connectionMonitor: ConnectionMonitor = createConnectionMonitor(
  readNavigatorConnectionHint(navigator as Parameters<typeof readNavigatorConnectionHint>[0]),
);
const netModeUX: NetModeUXState = createNetModeUXState(connectionMonitor.tier);
let netNoticeTimer = 0;
let lastPingProbeAt = 0;
let pingProbeInFlight = false;
let connectionListenersAttached = false;
let consecutivePollFailures = 0;

function applyConnectionTierToDocument(): void {
  const tier = connectionMonitor.tier;
  if (tier === "fast") {
    delete document.documentElement.dataset.netTier;
  } else {
    document.documentElement.dataset.netTier = tier;
  }

  const transition = syncNetModeUX(netModeUX, tier, Date.now());
  if (transition.entered2G) {
    window.clearTimeout(netNoticeTimer);
    netNoticeTimer = 0;
    announceSR(t("net_mode_2g_title"));
  } else if (transition.restoredStandard) {
    announceSR(t("net_mode_restored_notice"));
    window.clearTimeout(netNoticeTimer);
    netNoticeTimer = window.setTimeout(() => {
      netNoticeTimer = 0;
      if (expireNetModeNotice(netModeUX, Date.now())) {
        render();
      }
    }, NET_MODE_RESTORED_NOTICE_MS + 50);
  }
  if (transition.changed && state.lastRenderedView !== "") {
    render();
  }
}

function shouldReduceEffects(): boolean {
  return prefersReducedMotion() || shouldDegradeVisuals(connectionMonitor.tier);
}

function noteMeasuredRtt(rttMs: number): void {
  if (recordRttSample(connectionMonitor, rttMs)) {
    applyConnectionTierToDocument();
    if (state.initialized) {
      syncRefreshLoop();
    }
  }
}

function sampleInitialResourceTimings(): void {
  try {
    const entries = performance.getEntriesByType("resource") as PerformanceResourceTiming[];
    let changed = false;
    for (const entry of entries) {
      if (!/\/assets\/app(\.[a-f0-9]+)?\.(js|css)($|\?)/.test(entry.name || "")) {
        continue;
      }
      // transferSize === 0 indicates cache hit or opaque response: do not
      // treat cached reads as fast network bandwidth.
      if (!entry.transferSize || entry.transferSize < 1024) {
        continue;
      }
      const bytes = entry.encodedBodySize > 0 ? entry.encodedBodySize : entry.transferSize;
      const downloadMs = entry.responseEnd - entry.responseStart;
      if (downloadMs >= 20) {
        changed = recordTransferSample(connectionMonitor, bytes, downloadMs) || changed;
      }
    }
    if (changed) {
      applyConnectionTierToDocument();
    }
  } catch {
    // PerformanceResourceTiming unavailable in older environments.
  }
}

async function probeConnectionPing(force = false): Promise<void> {
  if (state.localWasm || pingProbeInFlight) {
    return;
  }
  const now = Date.now();
  if (!force && now - lastPingProbeAt < SETUP_REPROBE_MS) {
    return;
  }
  pingProbeInFlight = true;
  lastPingProbeAt = now;
  const started = performance.now();
  const controller = new AbortController();
  const timeoutHandle = window.setTimeout(() => controller.abort(), PING_TIMEOUT_MS);
  try {
    const response = await fetch("/api/ping", {
      method: "GET",
      cache: "no-store",
      credentials: "same-origin",
      signal: controller.signal,
    });
    if (response.ok) {
      await response.text();
      noteMeasuredRtt(performance.now() - started);
    }
  } catch {
    // Probe is advisory; gameplay requests handle offline fallback.
  } finally {
    window.clearTimeout(timeoutHandle);
    pingProbeInFlight = false;
  }
}

function attachConnectionListeners(): void {
  if (connectionListenersAttached) {
    return;
  }
  connectionListenersAttached = true;

  const nav = navigator as Navigator & {
    connection?: EventTarget;
    mozConnection?: EventTarget;
    webkitConnection?: EventTarget;
  };
  const conn = nav.connection || nav.mozConnection || nav.webkitConnection;
  if (conn && typeof conn.addEventListener === "function") {
    conn.addEventListener("change", () => {
      const hint = readNavigatorConnectionHint(nav as Parameters<typeof readNavigatorConnectionHint>[0]);
      if (applyPassiveHint(connectionMonitor, hint)) {
        applyConnectionTierToDocument();
        if (state.initialized) {
          syncRefreshLoop();
        }
      }
      void probeConnectionPing(true);
    });
  }

  window.addEventListener("online", () => {
    consecutivePollFailures = 0;
    void probeConnectionPing(true);
    if (!state.initialized || document.hidden || !state.bundle) {
      return;
    }
    if (state.queue?.phase === "waiting") {
      void pollQueueStatus().then(() => {
        state.error = "";
        render();
      }).catch(() => {});
      return;
    }
    if (!state.localWasm) {
      void syncSnapshot({ withEvents: true }).then(() => {
        state.error = "";
        render();
      }).catch(() => {});
    }
  });
}

let fxSeq = 0;
let refreshTimer = 0;
let fxTimer = 0;
let shakeTimeout = 0;
let pulseTimeout = 0;
let apiCallCount = 0;
let sessionEpoch = 0;
let pollAbortController: AbortController | null = null;
let perfHudEl: HTMLElement | null = null;
if (PERF_HUD_ENABLED) {
  perfHudEl = document.createElement("div");
  perfHudEl.className = "perf-hud";
  perfHudEl.setAttribute("aria-live", "off");
  root.appendChild(perfHudEl);
}

const initialInviteFromUrl = extractInviteFromLocation();
const initialInviteMetaFromUrl = initialInviteFromUrl ? parseInviteMeta(window.location.search, window.location.hash) : EMPTY_INVITE_META;
const initialAgentParams = extractAgentParamsFromLocation();

const initialSessionId = sessionStorage.getItem(SESSION_KEY) || "";

const state: AppState = {
  sessionId: initialSessionId,
  localWasm: false,
  locale: readLocale(localStorage.getItem(LOCALE_KEY)),
  bundle: null,
  events: [],
  playerName: initialAgentParams.agentMode && initialAgentParams.name
    ? initialAgentParams.name
    : (localStorage.getItem(PLAYER_KEY) || ""),
  relayURL: localStorage.getItem(RELAY_KEY) || "",
  pendingInvite: initialInviteFromUrl,
  inviteMeta: initialInviteMetaFromUrl,
  inviteRole: initialInviteMetaFromUrl.numPlayers === 2 ? "opponent" : "partner",
  inviteRoleNotice: "",
  variant: initialAgentParams.variant || normalizeVariant(localStorage.getItem(VARIANT_KEY)),
  cpuProfile: normalizeCPUProfile(localStorage.getItem(CPU_PROFILE_KEY)),
  soundOn: parseSoundPref(localStorage.getItem(SOUND_KEY)),
  signalPopoverOpen: false,
  activeSignalBadge: null,
  spectatorMode: false,
  spectatorCode: new URLSearchParams(window.location.search).get("assistir")?.trim().toUpperCase() || "",
  spectatorCount: 0,
  turnTimer: null,
  turnTimerReceivedAt: 0,
  streamStatus: "idle",
  shareStatus: "",
  spectatorLinkCopied: false,
  tutorialOpen: window.location.hash === "#how-to-play" || window.location.hash === "#como-jogar",
  tutorialLang: readLocale(localStorage.getItem(LOCALE_KEY)),
  privacyOpen: window.location.hash === "#privacidade" || window.location.hash === "#privacy",
  privacyLang: window.location.hash === "#privacy" ? "en-US" : window.location.hash === "#privacidade" ? "pt-BR" : readLocale(localStorage.getItem(LOCALE_KEY)),
  matchStartedSeen: false,
  queue: null,
  queueCounts: null,
  onlineTab: initialInviteFromUrl ? "join" : "host",
  offlinePlayers: 2,
  onlinePlayers: 4,
  publicPlayers: 2,
  agentMode: initialAgentParams.agentMode,
  agentAutoJoinPending: Boolean(initialInviteFromUrl && initialAgentParams.autojoin),
  agentAutoStartMode: initialAgentParams.autostart,
  agentTab: "online",
  agentName: initialAgentParams.name || "LLM-Agent",
  agentRole: initialAgentParams.role,
  agentSoloPlayers: initialAgentParams.players,
  agentSetupOpen: false,
  openAgentPanel: false,
  error: "",
  busyForm: "",
  initialized: false,
  boot: createBootProgress({ hasSession: Boolean(initialSessionId) }),
  viewSig: "",
  fxSig: "",
  lastRenderedView: "",
  lastMatchSig: "",
  lastMatchChangeAt: 0,
  lastStateRev: "",
  drawerOpen: false,
  hasUnreadDrawer: false,
  uiFx: {
    animatedCardKeys: new Set<string>(),
    animatedViraKey: "",
    trucoCall: null,
    lastRaiseSignal: "",
    lastMao11Key: "",
    lastMaoFerroKey: "",
    stakeAnim: null,
    callTransition: null,
    turnHandoffUntil: 0,
    prevTrickResults: [],
    announcement: null,
    confetti: null,
    trickReveal: null,
    pendingHandBanner: null,
    scoreAnim: null,
  },
};

document.documentElement.lang = state.locale === "en-US" ? "en" : "pt-BR";

const tableSounds = new TableSounds(state.soundOn);
// Autoplay policy: the AudioContext may only start from a user gesture.
// Unlock on the first pointer/key interaction anywhere; sounds that would
// have played before that are dropped, never queued (see sound.ts).
// click/touchend are required for iOS/Safari: WebKit does not count
// pointerdown/touchstart as an audio user gesture, so without them the
// context would stay suspended and the table would be silent on iPhone.
root.addEventListener("pointerdown", () => tableSounds.unlock(), { passive: true });
root.addEventListener("click", () => tableSounds.unlock(), { passive: true });
root.addEventListener("touchend", () => tableSounds.unlock(), { passive: true });
root.addEventListener("keydown", () => tableSounds.unlock());

root.addEventListener("submit", (event) => {
  const form = (event.target as HTMLElement | null)?.closest<HTMLFormElement>("form[data-api-action]");
  if (!form) {
    return;
  }
  event.preventDefault();
  void submitForm(form);
});

root.addEventListener("click", (event) => {
  const target = event.target as HTMLElement | null;
  if (!target) {
    return;
  }

  const openTutorial = target.closest<HTMLElement>("[data-open-tutorial]");
  if (openTutorial) {
    pendingFocusRestoreSelector = selectorForFocusable(openTutorial);
    state.tutorialOpen = true;
    state.tutorialLang = state.locale;
    window.history.replaceState({}, "", "#how-to-play");
    render();
    focusViewHeading();
    window.scrollTo({ top: 0, left: 0 });
    return;
  }

  const closeTutorial = target.closest<HTMLElement>("[data-close-tutorial]");
  if (closeTutorial) {
    state.tutorialOpen = false;
    if (window.location.hash === "#how-to-play" || window.location.hash === "#como-jogar") {
      window.history.replaceState({}, "", window.location.pathname + window.location.search);
    }
    render();
    restorePendingOpenerFocus();
    window.scrollTo({ top: 0, left: 0 });
    return;
  }

  const tutorialLangBtn = target.closest<HTMLElement>("[data-tutorial-lang]");
  if (tutorialLangBtn) {
    state.tutorialLang = tutorialLangBtn.dataset.tutorialLang === "en-US" ? "en-US" : "pt-BR";
    render();
    return;
  }

  const openPrivacy = target.closest<HTMLElement>("[data-open-privacy]");
  if (openPrivacy) {
    pendingFocusRestoreSelector = selectorForFocusable(openPrivacy);
    state.privacyOpen = true;
    state.privacyLang = state.locale;
    window.history.replaceState({}, "", state.locale === "en-US" ? "#privacy" : "#privacidade");
    render();
    focusViewHeading();
    window.scrollTo({ top: 0, left: 0 });
    return;
  }

  const closePrivacy = target.closest<HTMLElement>("[data-close-privacy]");
  if (closePrivacy) {
    state.privacyOpen = false;
    if (window.location.hash === "#privacidade" || window.location.hash === "#privacy") {
      window.history.replaceState(
        {},
        "",
        state.tutorialOpen
          ? "#how-to-play"
          : window.location.pathname + window.location.search,
      );
    }
    render();
    restorePendingOpenerFocus();
    window.scrollTo({ top: 0, left: 0 });
    return;
  }

  const privacyLangBtn = target.closest<HTMLElement>("[data-privacy-lang]");
  if (privacyLangBtn) {
    state.privacyLang = privacyLangBtn.dataset.privacyLang === "en-US" ? "en-US" : "pt-BR";
    window.history.replaceState({}, "", state.privacyLang === "en-US" ? "#privacy" : "#privacidade");
    render();
    return;
  }

  const cpuProfileBtn = target.closest<HTMLElement>("[data-cpu-profile]");
  if (cpuProfileBtn?.dataset.cpuProfile) {
    const next = normalizeCPUProfile(cpuProfileBtn.dataset.cpuProfile);
    state.cpuProfile = next;
    localStorage.setItem(CPU_PROFILE_KEY, next);
    render();
    return;
  }

  const toggleSignalBtn = target.closest<HTMLElement>("[data-toggle-signals]");
  if (toggleSignalBtn) {
    state.signalPopoverOpen = !state.signalPopoverOpen;
    render();
    return;
  }

  const sendSignalBtn = target.closest<HTMLElement>("[data-send-signal]");
  if (sendSignalBtn?.dataset.sendSignal) {
    const sig = sendSignalBtn.dataset.sendSignal;
    state.signalPopoverOpen = false;
    void (async () => {
      try {
        const res = await sendRequest("sendSignal", { signal: sig });
        if (res.ok) {
          updateStateFromResult(res);
          state.error = "";
        } else {
          state.error = res.error || "signal_failed";
        }
      } catch (err) {
        state.error = errorMessage(err);
      }
      render();
    })();
    return;
  }

  const copySpecBtn = target.closest<HTMLElement>("[data-copy-spectator-link]");
  if (copySpecBtn?.dataset.copySpectatorLink) {
    const code = copySpecBtn.dataset.copySpectatorLink;
    const url = `${window.location.origin}/?assistir=${encodeURIComponent(code)}`;
    void (async () => {
      try {
        await navigator.clipboard?.writeText(url);
      } catch {
        // ignore clipboard failure
      }
      state.spectatorLinkCopied = true;
      render();
      window.setTimeout(() => {
        state.spectatorLinkCopied = false;
        render();
      }, 2500);
    })();
    return;
  }

  const shareCardBtn = target.closest<HTMLElement>("[data-share-card]");
  if (shareCardBtn) {
    const match = state.bundle?.match;
    if (match) {
      const localTeamId = localTeam(match);
      void shareMatchCard({
        locale: state.locale,
        youWon: match.WinnerTeam === localTeamId,
        usScore: teamScore(match, localTeamId),
        themScore: teamScore(match, localTeamId === 0 ? 1 : 0),
        variant: matchVariant(match),
        numPlayers: match.NumPlayers,
        isMaoDeFerro: match.CurrentHand.IsMaoDeFerro,
        series: state.bundle?.series,
      }).then((outcome) => {
        state.shareStatus = outcome === "shared"
          ? (state.locale === "en-US" ? "Shared!" : "Compartilhado!")
          : outcome === "downloaded"
            ? (state.locale === "en-US" ? "Image saved + link copied!" : "Imagem salva + link copiado!")
            : (state.locale === "en-US" ? "Link copied!" : "Link copiado!");
        render();
        window.setTimeout(() => {
          state.shareStatus = "";
          render();
        }, 3500);
      });
    }
    return;
  }

  const tutorialScroll = target.closest<HTMLElement>("[data-tutorial-scroll]");
  if (tutorialScroll?.dataset.tutorialScroll) {
    const sectionEl = document.getElementById(tutorialScroll.dataset.tutorialScroll);
    if (sectionEl) {
      sectionEl.scrollIntoView({ behavior: shouldReduceEffects() ? "auto" : "smooth", block: "start" });
      const heading = sectionEl.querySelector<HTMLElement>("h3, h2, h1") || sectionEl;
      heading.setAttribute("tabindex", "-1");
      heading.focus({ preventScroll: true });
    }
    return;
  }

  const copyButton = target.closest<HTMLElement>("[data-copy-text]");
  if (copyButton) {
    void copyInvite(copyButton);
    return;
  }

  const onlineTabBtn = target.closest<HTMLElement>("[data-online-tab]");
  if (onlineTabBtn) {
    const rawTab = onlineTabBtn.dataset.onlineTab;
    const nextTab = rawTab === "join" ? "join" : rawTab === "host" ? "host" : "public";
    if (state.onlineTab !== nextTab) {
      state.onlineTab = nextTab;
      render();
      if (nextTab === "public" && !state.localWasm) {
        void refreshPublicQueueCounts();
      }
    }
    return;
  }

  const switchVariantBtn = target.closest<HTMLElement>("[data-switch-variant]");
  if (switchVariantBtn) {
    const nextVariant = normalizeVariant(switchVariantBtn.dataset.switchVariant);
    if (state.variant !== nextVariant) {
      state.variant = nextVariant;
      localStorage.setItem(VARIANT_KEY, state.variant);
      render();
    }
    return;
  }

  const queueBack = target.closest<HTMLElement>("[data-queue-back]");
  if (queueBack) {
    state.queue = null;
    render();
    return;
  }

  const agentTabBtn = target.closest<HTMLElement>("[data-agent-tab]");
  if (agentTabBtn) {
    const nextTab = agentTabBtn.dataset.agentTab === "solo" ? "solo" : "online";
    if (state.agentTab !== nextTab) {
      state.agentTab = nextTab;
      render();
    }
    return;
  }

  const toggleAgentSetup = target.closest<HTMLElement>("[data-toggle-agent-setup]");
  if (toggleAgentSetup) {
    state.agentSetupOpen = !state.agentSetupOpen;
    render();
    return;
  }

  const dismissInvite = target.closest<HTMLElement>("[data-dismiss-invite]");
  if (dismissInvite) {
    state.pendingInvite = "";
    state.inviteMeta = EMPTY_INVITE_META;
    state.inviteRoleNotice = "";
    clearInviteFromUrl();
    render();
    return;
  }

  const soundToggle = target.closest<HTMLElement>("[data-toggle-sound]");
  if (soundToggle) {
    state.soundOn = !state.soundOn;
    localStorage.setItem(SOUND_KEY, soundPrefValue(state.soundOn));
    tableSounds.setEnabled(state.soundOn);
    render();
    if (state.soundOn) {
      tableSounds.play({ kind: "preview" });
    }
    return;
  }

  const drawerToggle = target.closest<HTMLElement>("[data-toggle-drawer]");
  if (drawerToggle) {
    const opening = !state.drawerOpen;
    if (opening) {
      pendingFocusRestoreSelector = '[data-toggle-drawer="true"].topbar-drawer-btn';
    }
    state.drawerOpen = opening;
    if (state.drawerOpen) {
      state.hasUnreadDrawer = false;
    }
    render();
    if (!opening) {
      restorePendingOpenerFocus();
    }
    return;
  }

  if (target.matches("[data-close-drawer-backdrop]")) {
    if (state.drawerOpen) {
      state.drawerOpen = false;
      render();
      restorePendingOpenerFocus();
    }
    return;
  }

  const bootRetry = target.closest<HTMLElement>("[data-boot-retry]");
  if (bootRetry) {
    void bootstrap();
    return;
  }

  const dismissBanner = target.closest<HTMLElement>("[data-dismiss-error]");
  if (dismissBanner) {
    state.error = "";
    render();
  }
});

root.addEventListener("input", (event) => {
  const input = event.target as HTMLInputElement | null;
  if (!input) {
    return;
  }
  if (input.name === "name" || input.dataset.syncPlayerName === "true") {
    const val = input.value;
    state.playerName = val;
    if (val.trim() !== "") {
      localStorage.setItem(PLAYER_KEY, val.trim());
    }
    for (const other of root.querySelectorAll<HTMLInputElement>('input[name="name"], input[data-sync-player-name="true"]')) {
      if (other !== input && other.value !== val) {
        other.value = val;
      }
    }
  }
  if (input.dataset.agentName === "true") {
    state.agentName = input.value;
    syncAgentOutputs();
  }
});

root.addEventListener("keydown", (event) => {
  const target = event.target as HTMLElement | null;
  if (!target) {
    return;
  }

  // WAI-ARIA tablist arrow/Home/End keyboard navigation.
  const tab = target.closest<HTMLElement>('[role="tab"]');
  if (tab && (event.key === "ArrowLeft" || event.key === "ArrowRight" || event.key === "Home" || event.key === "End")) {
    const tablist = tab.closest<HTMLElement>('[role="tablist"]');
    if (tablist) {
      const tabs = Array.from(tablist.querySelectorAll<HTMLElement>('[role="tab"]:not([disabled])'));
      const idx = tabs.indexOf(tab);
      if (idx >= 0 && tabs.length > 1) {
        event.preventDefault();
        let nextIdx = idx;
        if (event.key === "ArrowRight") {
          nextIdx = (idx + 1) % tabs.length;
        } else if (event.key === "ArrowLeft") {
          nextIdx = (idx - 1 + tabs.length) % tabs.length;
        } else if (event.key === "Home") {
          nextIdx = 0;
        } else if (event.key === "End") {
          nextIdx = tabs.length - 1;
        }
        const nextTab = tabs[nextIdx];
        if (nextTab) {
          nextTab.focus();
          nextTab.click();
        }
      }
      return;
    }
  }

  if (event.key !== "Enter" && event.key !== " ") {
    return;
  }
  const copyTarget = target.closest<HTMLElement>("[data-copy-text][role='button']");
  if (copyTarget) {
    event.preventDefault();
    void copyInvite(copyTarget);
  }
});

root.addEventListener("change", (event) => {
  const target = event.target as HTMLElement | null;
  if (!target) {
    return;
  }
  if (target instanceof HTMLSelectElement && target.name === "locale") {
    void applyLocale(readLocale(target.value));
    return;
  }
  if (target instanceof HTMLInputElement && target.type === "radio" && target.name === "variant") {
    state.variant = normalizeVariant(target.value);
    localStorage.setItem(VARIANT_KEY, state.variant);
    render();
    return;
  }
  if (target instanceof HTMLInputElement && target.type === "radio" && target.name === "numPlayers") {
    const count = target.value === "4" ? 4 : 2;
    const scope = target.dataset.playersScope;
    if (scope === "offline") {
      state.offlinePlayers = count;
    } else if (scope === "online") {
      state.onlinePlayers = count;
    } else if (scope === "public") {
      state.publicPlayers = count;
    } else if (scope === "agent-solo") {
      state.agentSoloPlayers = count;
      syncAgentOutputs();
    }
  }
  if (target instanceof HTMLInputElement && target.type === "radio" && target.name === "role" && target.dataset.inviteRole === "true") {
    state.inviteRole = target.value === "opponent" ? "opponent" : "partner";
    return;
  }
  if (target instanceof HTMLSelectElement && target.dataset.agentRole === "true") {
    const r = target.value;
    state.agentRole = r === "partner" || r === "opponent" ? r : "auto";
    syncAgentOutputs();
  }
});

window.addEventListener("keydown", (event) => {
  if (event.key === "Tab") {
    const activeDialog = viewLayer.querySelector<HTMLElement>('[role="dialog"][aria-modal="true"]');
    if (activeDialog) {
      const focusables = getFocusableElements(activeDialog);
      if (focusables.length > 0) {
        const first = focusables[0];
        const last = focusables[focusables.length - 1];
        const current = document.activeElement as HTMLElement | null;
        if (event.shiftKey) {
          if (!current || current === first || !activeDialog.contains(current)) {
            event.preventDefault();
            last.focus();
          }
        } else if (!current || current === last || !activeDialog.contains(current)) {
          event.preventDefault();
          first.focus();
        }
      }
      return;
    }
  }
  if (event.key === "Escape") {
    if (state.drawerOpen) {
      event.preventDefault();
      state.drawerOpen = false;
      render();
      restorePendingOpenerFocus();
      return;
    }
    if (state.privacyOpen) {
      event.preventDefault();
      state.privacyOpen = false;
      if (window.location.hash === "#privacidade" || window.location.hash === "#privacy") {
        window.history.replaceState(
          {},
          "",
          state.tutorialOpen ? "#how-to-play" : window.location.pathname + window.location.search,
        );
      }
      render();
      restorePendingOpenerFocus();
      return;
    }
    if (state.tutorialOpen) {
      event.preventDefault();
      state.tutorialOpen = false;
      if (window.location.hash === "#how-to-play" || window.location.hash === "#como-jogar") {
        window.history.replaceState({}, "", window.location.pathname + window.location.search);
      }
      render();
      restorePendingOpenerFocus();
      return;
    }
  }
  if (
    event.defaultPrevented ||
    event.ctrlKey ||
    event.metaKey ||
    event.altKey ||
    state.busyForm ||
    state.drawerOpen ||
    state.tutorialOpen ||
    state.privacyOpen
  ) {
    return;
  }
  const active = document.activeElement as HTMLElement | null;
  if (
    active &&
    (active.tagName === "INPUT" ||
      active.tagName === "TEXTAREA" ||
      active.tagName === "SELECT" ||
      active.isContentEditable)
  ) {
    return;
  }
  const actions = state.bundle?.ui?.actions;
  if (!actions || !state.bundle?.match || state.bundle.match.MatchFinished) {
    return;
  }
  const key = event.key.toLowerCase();
  let formId = "";
  if (actions.must_respond) {
    const pendingTo = state.bundle.match.PendingRaiseTo || nextStake(state.bundle.match.CurrentHand.Stake, matchVariant(state.bundle.match));
    if (key === "a" && actions.can_accept) {
      formId = "accept";
    } else if ((key === "t" || key === "s") && actions.can_ask_or_raise && !state.bundle.match.CurrentHand.MaoDeOnzePending && pendingTo < MATCH_TARGET_POINTS) {
      formId = "raise";
    } else if ((key === "r" || key === "c") && actions.can_refuse) {
      formId = "refuse";
    }
  } else if (key === "t" && actions.can_ask_or_raise) {
    formId = "truco";
  }
  if (!formId) {
    return;
  }
  const form = root.querySelector<HTMLFormElement>(`form[data-form-id="${formId}"]`);
  if (!form) {
    return;
  }
  event.preventDefault();
  void submitForm(form);
});

document.addEventListener("visibilitychange", () => {
  if (document.hidden) {
    window.clearTimeout(refreshTimer);
    stopSSEStream();
    return;
  }
  if (!state.bundle) {
    return;
  }
  ensureSSEStream();
  void probeConnectionPing();
  if (state.queue?.phase === "waiting") {
    // Back from a hidden tab: the queue entry may have expired while no
    // heartbeat polls ran — check right away instead of waiting a tick.
    void (async () => {
      try {
        await pollQueueStatus();
        state.error = "";
      } catch (error) {
        state.error = errorMessage(error);
      }
      render();
    })();
    return;
  }
  if (currentView() === "setup" && !state.localWasm) {
    void refreshPublicQueueCounts();
    return;
  }
  if (!isOnlineMode() && currentView() === "game") {
    syncRefreshLoop();
    return;
  }
  void (async () => {
    try {
      await syncSnapshot({ withEvents: true });
      state.error = "";
    } catch (error) {
      state.error = errorMessage(error);
    }
    render();
  })();
});

void bootstrap();

let bootstrapping = false;

async function bootstrap(): Promise<void> {
  if (bootstrapping) {
    return;
  }
  bootstrapping = true;
  sampleInitialResourceTimings();
  applyConnectionTierToDocument();
  attachConnectionListeners();
  installAgentWindowBridge();
  // The bundle is running, so the download stage is genuinely complete.
  state.boot = createBootProgress({ hasSession: Boolean(state.sessionId) });
  markBootStageDone(state.boot, "download");
  state.error = "";
  render();
  const stageTimeoutMs = (): number => bootTimeoutForTier(connectionMonitor.tier);
  try {
    const params = new URLSearchParams(window.location.search);
    const watchCode = (params.get("assistir") || "").trim().toUpperCase();
    // Register Service Worker for offline solo & cached shell (unless ?nosw=1).
    if ("serviceWorker" in navigator && params.get("nosw") !== "1" && window.location.protocol === "https:") {
      void navigator.serviceWorker.register("/sw.js").catch(() => {});
    }

    const savedResumeToken = loadResumeToken();
    let resumed = false;
    if (!watchCode && savedResumeToken && !state.pendingInvite) {
      try {
        const resumeRes = await sendRequest("resumeSession", { resumeToken: savedResumeToken }, { withSession: false, retryOnSessionMiss: false });
        if (resumeRes.ok && resumeRes.sessionId) {
          state.sessionId = resumeRes.sessionId;
          sessionStorage.setItem(SESSION_KEY, state.sessionId);
          if (resumeRes.resumeToken) {
            saveResumeToken(resumeRes.resumeToken);
          }
          updateStateFromResult(resumeRes);
          markBootStageDone(state.boot, "connect");
          markBootStageDone(state.boot, "session");
          markBootStageDone(state.boot, "table");
          resumed = true;
        } else {
          clearResumeToken();
        }
      } catch {
        clearResumeToken();
      }
    }

    if (!resumed && !state.sessionId) {
      await runBootStage(state.boot, "connect", createBrowserSession, { timeoutMs: stageTimeoutMs(), onChange: render });
      await runBootStage(state.boot, "session", setSessionLocale, { timeoutMs: stageTimeoutMs(), onChange: render });
    }
    if (!resumed) await runBootStage(state.boot, "table", async () => {
      if (watchCode) {
        const specRes = await sendRequest("spectate", { code: watchCode }, { retryOnSessionMiss: false });
        if (!specRes.ok) {
          throw new Error(specRes.error || "spectate");
        }
        state.spectatorMode = true;
        state.spectatorCode = watchCode;
        updateStateFromResult(specRes);
      } else if (state.agentAutoJoinPending && state.pendingInvite) {
        state.agentAutoJoinPending = false;
        const joinRes = await sendRequest("joinOnline", {
          key: state.pendingInvite,
          name: (state.playerName || state.agentName || "LLM-Agent").trim(),
          role: state.agentRole,
        });
        if (!joinRes.ok) {
          if (joinRes.bundle) {
            updateStateFromResult(joinRes);
          }
          throw new Error(joinRes.error || "joinOnline");
        }
        updateStateFromResult(joinRes);
        state.pendingInvite = "";
        clearInviteFromUrl();
        await syncSnapshot({ withEvents: true });
      } else if (state.agentAutoStartMode === "offline") {
        state.agentAutoStartMode = "";
        const startRes = await startSoloWithFallback({
          name: (state.playerName || state.agentName || "LLM-Agent").trim(),
          numPlayers: state.agentSoloPlayers,
          variant: state.variant,
        });
        if (!startRes.ok) {
          if (startRes.bundle) {
            updateStateFromResult(startRes);
          }
          throw new Error(startRes.error || "startGame");
        }
        updateStateFromResult(startRes);
      } else {
        await syncSnapshot({ withEvents: true });
        // Reload while queued (or just matched): restore the waiting
        // screen / table from the server-side queue state. Best-effort —
        // a failure here must not fail the boot.
        if (!state.bundle?.match && !isOnlineMode()) {
          try {
            const queueRes = await sendRequest("publicQueueStatus", undefined, { retryOnSessionMiss: false });
            if (queueRes.ok) {
              updateStateFromResult(queueRes);
            }
          } catch {
            // Queue restore is optional; setup remains usable.
          }
        }
      }
    }, { timeoutMs: stageTimeoutMs(), onChange: render });
    state.initialized = true;
    state.error = "";
    if (!state.localWasm && connectionMonitor.rttSamples === 0) {
      void probeConnectionPing();
    }
    if (currentView() === "setup" && !state.localWasm) {
      void refreshPublicQueueCounts();
    }
  } catch {
    // A complete local engine is the offline path: do not leave the user at
    // the boot error screen when only the API is unavailable.
    if (!(await fallbackToLocalWasm())) {
      // runBootStage already recorded which stage failed; renderBootProgress
      // shows it with a retry button instead of a generic banner.
    }
  } finally {
    bootstrapping = false;
  }
  render();
}

let localWasmLoad: Promise<void> | null = null;

const ONLINE_ONLY_ACTIONS = new Set([
  "createSession",
  "resumeSession",
  "spectate",
  "startOnlineHost",
  "joinOnline",
  "startOnlineMatch",
  "joinPublicQueue",
  "publicQueueStatus",
  "publicQueueCounts",
  "leavePublicQueue",
  "sendHostVote",
  "requestReplacementInvite",
  "pullOnlineEvents",
  "leaveSession",
]);

function isOnlineOnlyAction(action: string): boolean {
  return ONLINE_ONLY_ACTIONS.has(action);
}

function resolveWasmUrl(): string {
  const meta = document.querySelector<HTMLMetaElement>('meta[name="truco-wasm-url"]');
  return meta?.content || "/assets/truco.wasm";
}

async function instantiateLocalWasm(
  wasmUrl: string,
  go: GoWasmRuntime,
): Promise<WebAssembly.WebAssemblyInstantiatedSource> {
  const response = await fetch(wasmUrl);
  if (!response.ok) {
    throw new Error(`WASM HTTP ${response.status}`);
  }
  if (typeof WebAssembly.instantiateStreaming === "function") {
    const contentType = (response.headers.get("content-type") || "").toLowerCase();
    if (contentType.includes("application/wasm")) {
      const fallback = response.clone();
      try {
        return await WebAssembly.instantiateStreaming(response, go.importObject);
      } catch {
        const bytes = await fallback.arrayBuffer();
        return WebAssembly.instantiate(bytes, go.importObject);
      }
    }
  }
  const bytes = await response.arrayBuffer();
  return WebAssembly.instantiate(bytes, go.importObject);
}

async function loadLocalWasm(): Promise<void> {
  if (window.trucoWasmDispatch) {
    return;
  }
  if (!window.Go) {
    throw new Error("runtime WASM indisponível");
  }
  if (!localWasmLoad) {
    localWasmLoad = (async () => {
      const go = new window.Go!();
      const result = await instantiateLocalWasm(resolveWasmUrl(), go);
      void go.run(result.instance);
      const deadline = Date.now() + 15_000;
      while (!window.trucoWasmDispatch && Date.now() < deadline) {
        await new Promise((resolve) => window.setTimeout(resolve, 10));
      }
      if (!window.trucoWasmDispatch) {
        throw new Error("runtime WASM não iniciou");
      }
    })().catch((error) => {
      localWasmLoad = null;
      throw error;
    });
  }
  await localWasmLoad;
}

async function enableLocalWasm(): Promise<void> {
  await loadLocalWasm();
  if (state.localWasm) {
    return;
  }
  const initRaw = window.trucoWasmInit?.();
  if (!initRaw) {
    throw new Error("runtime WASM não expôs o inicializador");
  }
  const initResult = normalizeApiResult(JSON.parse(initRaw));
  if (!initResult.ok) {
    throw new Error(initResult.error || "falha ao inicializar modo local");
  }
  const localeRaw = window.trucoWasmDispatch?.("setLocale", JSON.stringify({ locale: state.locale }));
  if (!localeRaw) {
    throw new Error("runtime WASM indisponível");
  }
  const localeResult = normalizeApiResult(JSON.parse(localeRaw));
  if (!localeResult.ok) {
    throw new Error(localeResult.error || "falha ao aplicar idioma no modo local");
  }
  state.localWasm = true;
  state.sessionId = "local-wasm";
  state.lastStateRev = "";
  consecutivePollFailures = 0;
  sessionStorage.removeItem(SESSION_KEY);
  state.bundle = localeResult.bundle || initResult.bundle || null;
  state.events = [];
  resetClientMatchState(true);
}

async function localWasmRequest(action: string, body?: Record<string, unknown>): Promise<ApiResult> {
  await enableLocalWasm();
  const raw = window.trucoWasmDispatch?.(action, JSON.stringify(body || {}));
  if (!raw) {
    throw new Error("runtime WASM indisponível");
  }
  return normalizeApiResult(JSON.parse(raw));
}

async function fallbackToLocalWasm(): Promise<boolean> {
  try {
    await enableLocalWasm();
    const result = await localWasmRequest("snapshot");
    updateStateFromResult(result);
    markBootStageDone(state.boot, "connect");
    markBootStageDone(state.boot, "session");
    markBootStageDone(state.boot, "table");
    state.boot.failedStage = null;
    state.boot.error = "";
    state.initialized = true;
    state.error = "";
    return true;
  } catch {
    return false;
  }
}

async function leaveLocalWasm(): Promise<void> {
  if (state.localWasm) {
    window.trucoWasmClose?.();
  }
  state.localWasm = false;
  state.sessionId = "";
  state.lastStateRev = "";
  consecutivePollFailures = 0;
  sessionStorage.removeItem(SESSION_KEY);
  state.bundle = null;
  resetClientMatchState(true);
}

async function ensureSession(force = false): Promise<void> {
  if (state.localWasm) {
    return;
  }
  if (!force && state.sessionId) {
    return;
  }
  await createBrowserSession();
  await setSessionLocale();
}

// Transition from offline local WASM back to a real API session only after
// createSession succeeds, so staying offline preserves the local engine state.
async function ensureOnlineSession(): Promise<void> {
  if (!state.localWasm) {
    await ensureSession();
    return;
  }
  const result = await sendRequest("createSession", undefined, { withSession: false, retryOnSessionMiss: false });
  if (!result.ok || !result.sessionId) {
    throw new Error(result.error || "failed to create browser session");
  }
  await leaveLocalWasm();
  state.sessionId = result.sessionId;
  sessionStorage.setItem(SESSION_KEY, state.sessionId);
  await setSessionLocale();
}

async function createBrowserSession(): Promise<void> {
  const result = await sendRequest("createSession", undefined, { withSession: false, retryOnSessionMiss: false });
  if (!result.ok || !result.sessionId) {
    throw new Error(result.error || "failed to create browser session");
  }

  state.sessionId = result.sessionId;
  sessionStorage.setItem(SESSION_KEY, state.sessionId);
  if (result.resumeToken) {
    saveResumeToken(result.resumeToken);
  }
}

async function setSessionLocale(): Promise<void> {
  const localeResult = await sendRequest("setLocale", { locale: state.locale }, { retryOnSessionMiss: false });
  updateStateFromResult(localeResult);
}

async function applyLocale(locale: LocaleCode): Promise<void> {
  state.locale = locale;
  localStorage.setItem(LOCALE_KEY, locale);
  document.documentElement.lang = locale === "en-US" ? "en" : "pt-BR";

  try {
    if (!state.sessionId) {
      await ensureSession();
    }
    const result = await sendRequest("setLocale", { locale });
    updateStateFromResult(result);
    state.error = "";
  } catch (error) {
    state.error = errorMessage(error);
  }

  render();
}

async function startSoloWithFallback(
  payload: Record<string, unknown>,
  expectedEpoch?: number,
): Promise<ApiResult> {
  const preferServerSolo =
    shouldAvoidWasmSolo(connectionMonitor.tier, Boolean(window.trucoWasmDispatch)) && !state.localWasm;
  if (!preferServerSolo) {
    await enableLocalWasm();
    return localWasmRequest("startGame", payload);
  }
  try {
    await ensureSession();
    const serverResult = await sendRequest("startGame", payload, { forceServer: true });
    if (
      serverResult.ok ||
      !shouldFallbackSoloToWasm({
        httpStatus: serverResult.httpStatus,
        errorCode: serverResult.error_code,
      })
    ) {
      return serverResult;
    }
  } catch (error) {
    if (error instanceof DOMException && error.name === "AbortError") {
      throw error;
    }
    // Network/timeout/API failure on slow link: fall back transparently to
    // local WASM so solo remains playable when the API is unreachable.
  }
  if (expectedEpoch !== undefined && sessionEpoch !== expectedEpoch) {
    return { ok: false, error: "" };
  }
  await enableLocalWasm();
  return localWasmRequest("startGame", payload);
}

async function submitForm(form: HTMLFormElement): Promise<void> {
  const action = form.dataset.apiAction;
  if (!action || state.busyForm) {
    return;
  }

  // If the user explicitly interacts during a visual trick hold, flush it immediately
  flushPendingVisualHold();

  pollAbortController?.abort();
  pollAbortController = null;
  const epochBeforeSubmit = sessionEpoch;

  const viewBeforeSubmit = currentView();
  let viewChanged = false;
  const payload = formPayload(form);
  const rawName = typeof payload.name === "string" ? payload.name.trim() : "";
  if (typeof payload.name === "string") {
    payload.name = rawName;
    if (!payload.name && (action === "startGame" || action === "startOnlineHost" || action === "joinPublicQueue")) {
      payload.name = t("name_placeholder");
    }
  }
  if ((action === "startGame" || action === "startOnlineHost" || action === "joinPublicQueue") && !payload.variant) {
    payload.variant = state.variant;
  }
  if ((action === "startGame" || action === "startOnlineMatch") && !payload.cpuProfile) {
    payload.cpuProfile = state.cpuProfile;
  }
  const requestedInviteRole: InviteRoleChoice | "" =
    action === "joinOnline" && (payload.role === "partner" || payload.role === "opponent")
      ? payload.role
      : "";
  const formId = form.dataset.formId || action;
  state.busyForm = formId;
  render();

  try {
    if (action === "joinOnline" && (!payload.name || String(payload.name).trim() === "")) {
      payload.name = t("invite_guest_default_name");
    }
    persistInputs(rawName ? payload : { ...payload, name: "" });
    let result: ApiResult;
    if (action === "startGame") {
      result = await startSoloWithFallback(payload, epochBeforeSubmit);
    } else {
      if (isOnlineOnlyAction(action)) {
        await ensureOnlineSession();
      } else if (!(action === "closeSession" && state.localWasm)) {
        await ensureSession();
      }
      result = await sendRequest(action, payload);
    }
    if (sessionEpoch !== epochBeforeSubmit && action !== "closeSession") {
      return;
    }

    if (!result.ok) {
      if (result.bundle) {
        updateStateFromResult(result);
      }
      throw new Error(result.error || action);
    }

    // In local (WASM) mode "Voltar ao menu" (reset) also has to leave the local
    // engine: the bridge only knows solo actions, so staying local would answer
    // the online tabs with "unsupported local action" until a reload. A new
    // solo match re-enters the local engine by itself (startGame below).
    if (action === "closeSession" || (action === "reset" && state.localWasm)) {
      if (state.localWasm) {
        await leaveLocalWasm();
        state.initialized = true;
      } else {
        clearSession();
        await ensureSession(true);
        state.events = [];
        await syncSnapshot({ withEvents: true });
      }
    } else {
      if (action === "reset" || action === "startGame") {
        resetClientMatchState(true);
      }
      updateStateFromResult(result);
      await syncAfterAction(action);
    }

    if (action === "leavePublicQueue" && result.queue?.status === "none") {
      // Explicit cancel: clear locally instead of reading "none" as an
      // expired wait. A matched result already cleared via the snapshot.
      state.queue = null;
    }
    if (action === "startOnlineHost" || action === "joinOnline") {
      // Invite-table fallback from the queue screen leaves the queue flow
      // (the server dropped the entry too).
      state.queue = null;
    }
    if (action === "closeSession" || action === "reset" || action === "startGame" || action === "startOnlineHost" || action === "joinPublicQueue") {
      state.inviteRoleNotice = "";
      state.signalPopoverOpen = false;
      state.activeSignalBadge = null;
    }
    if (action === "closeSession" || action === "reset") {
      state.spectatorMode = false;
      state.spectatorCode = "";
      state.spectatorCount = 0;
      state.turnTimer = null;
      stopSSEStream();
      if (action === "closeSession") {
        clearResumeToken();
      }
    }
    if (action === "joinOnline") {
      const lobby = state.bundle?.lobby;
      const slots = state.bundle?.ui?.lobby_slots || [];
      const localSlot = slots.find((slot) => slot.is_local);
      state.inviteRoleNotice = localSlot && lobby
        ? resolveInviteRoleConflict(requestedInviteRole, localSlot.seat, lobby.host_seat, lobby.num_players || slots.length)
        : "";
      state.pendingInvite = "";
      state.inviteMeta = EMPTY_INVITE_META;
      clearInviteFromUrl();
    }
    if (formId === "startAgentHost") {
      state.openAgentPanel = true;
    }
    if (action === "startGame" || action === "startOnlineHost" || action === "joinOnline" || action === "startOnlineMatch" || action === "joinPublicQueue") {
      state.tutorialOpen = false;
      state.privacyOpen = false;
    }

    viewChanged = currentView() !== viewBeforeSubmit;
    state.error = "";
  } catch (error) {
    const rawError = errorMessage(error);
    const joinErrorKind = action === "joinOnline" ? classifyJoinError(rawError) : "";
    state.error = joinErrorKind ? t(`invite_error_${joinErrorKind}`) : rawError;
  } finally {
    state.busyForm = "";
    render();
    if (viewChanged) {
      window.scrollTo({ top: 0, left: 0 });
    }
  }
}

async function syncAfterAction(action: string): Promise<void> {
  // Most actions already return the updated SnapshotBundle directly in their POST response.
  // Only poll events separately when in online mode for actions that don't drain events.
  if (action === "pollEvents" || action === "setLocale" || action === "reset") {
    return;
  }
  if (isOnlineMode() && (action === "play" || action === "truco" || action === "accept" || action === "refuse")) {
    await syncSnapshot({ withEvents: true });
  }
  // Just matched from the public queue: pull events/snapshot once so the
  // guest is dragged to the started table without waiting for the poll.
  if (isOnlineMode() && (action === "joinPublicQueue" || action === "publicQueueStatus" || action === "leavePublicQueue")) {
    await syncSnapshot({ withEvents: true });
  }
}

async function syncSnapshot(options: { withEvents: boolean; signal?: AbortSignal }): Promise<void> {
  await ensureSession();
  const action = options.withEvents ? "pollEvents" : "snapshot";
  const result = await sendRequest(action, undefined, { signal: options.signal });
  if (!result.ok) {
    throw new Error(result.error || "snapshot failed");
  }
  if (result.rev) {
    state.lastStateRev = result.rev;
  }
  if (result.unchanged) {
    return;
  }
  updateStateFromResult(result);
}

/**
 * One public-queue status poll (the waiting screen's heartbeat). The
 * response bundle drags a just-matched player to the table; a "none"
 * after waiting folds into the expired state with its fallbacks.
 */
async function pollQueueStatus(signal?: AbortSignal): Promise<void> {
  await ensureOnlineSession();
  const result = await sendRequest("publicQueueStatus", undefined, { signal });
  if (!result.ok) {
    throw new Error(result.error || "publicQueueStatus");
  }
  const wasWaiting = state.queue?.phase === "waiting";
  updateStateFromResult(result);
  if (wasWaiting && result.queue?.status === "matched" && isOnlineMode()) {
    await syncSnapshot({ withEvents: true, signal });
  }
}

/**
 * Best-effort refresh of live public-queue counts (2p & 4p across both
 * variants). Silent on network errors so setup stays clean offline.
 */
async function refreshPublicQueueCounts(signal?: AbortSignal): Promise<void> {
  if (state.localWasm) {
    return;
  }
  try {
    const result = await sendRequest("publicQueueCounts", undefined, {
      withSession: false,
      retryOnSessionMiss: false,
      signal,
    });
    if (result.ok && result.queueCounts) {
      const prevSig = computeViewSignature();
      state.queueCounts = result.queueCounts;
      if (computeViewSignature() !== prevSig) {
        render();
      }
    }
  } catch {
    // Live counts are advisory; ignore transient/abort errors silently.
  }
}

async function sendRequest(
  action: string,
  body?: Record<string, unknown>,
  options?: { withSession?: boolean; retryOnSessionMiss?: boolean; signal?: AbortSignal; forceServer?: boolean },
): Promise<ApiResult> {
  const withSession = options?.withSession ?? true;
  const retryOnSessionMiss = options?.retryOnSessionMiss ?? true;
  const avoidWasmSolo =
    Boolean(options?.forceServer) ||
    shouldAvoidWasmSolo(connectionMonitor.tier, Boolean(window.trucoWasmDispatch));
  if ((state.localWasm || (action === "startGame" && !avoidWasmSolo)) && !isOnlineOnlyAction(action)) {
    return localWasmRequest(action, body);
  }
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
    "X-Slim-Response": "1",
  };
  if (withSession && state.sessionId) {
    headers["X-Session-ID"] = state.sessionId;
  }
  if ((action === "pollEvents" || action === "snapshot") && state.bundle && state.lastStateRev) {
    headers["X-Last-State-Rev"] = state.lastStateRev;
  }

  let response: Response;
  let rawText: string;
  apiCallCount++;
  const reqStartedAt = performance.now();
  const reqTimeoutMs = requestTimeoutForTier(connectionMonitor.tier);
  const reqController = new AbortController();
  let timedOut = false;
  const externalSignal = options?.signal;
  const onExternalAbort = (): void => reqController.abort();
  if (externalSignal) {
    if (externalSignal.aborted) {
      reqController.abort();
    } else {
      externalSignal.addEventListener("abort", onExternalAbort, { once: true });
    }
  }
  const timeoutHandle = window.setTimeout(() => {
    timedOut = true;
    reqController.abort();
  }, reqTimeoutMs);
  try {
    response = await fetch(`/api/${action}`, {
      method: "POST",
      headers,
      body: body ? JSON.stringify(body) : undefined,
      credentials: "same-origin",
      signal: reqController.signal,
    });
    rawText = await response.text();
  } catch (error) {
    if (timedOut) {
      noteMeasuredRtt(reqTimeoutMs);
      throw new Error(t("error_fetch"));
    }
    if (externalSignal?.aborted || (error instanceof DOMException && error.name === "AbortError")) {
      throw error;
    }
    throw new Error(t("error_fetch"));
  } finally {
    window.clearTimeout(timeoutHandle);
    externalSignal?.removeEventListener("abort", onExternalAbort);
  }
  noteMeasuredRtt(performance.now() - reqStartedAt);

  let parsed: unknown = {};
  try {
    parsed = rawText ? JSON.parse(rawText) : {};
  } catch {
    if (!response.ok) {
      throw new Error(t("error_fetch"));
    }
    throw new Error(t("error_fetch"));
  }

  const result = normalizeApiResult(parsed);
  result.httpStatus = response.status;
  if (response.ok) {
    return result;
  }

  if (
    retryOnSessionMiss &&
    result.error_code === "session_not_found" &&
    action !== "createSession"
  ) {
    clearSession();
    await ensureSession(true);
    return sendRequest(action, body, {
      withSession,
      retryOnSessionMiss: false,
      signal: options?.signal,
      forceServer: options?.forceServer,
    });
  }

  return result;
}

function normalizeApiResult(raw: unknown): ApiResult {
  const source = isRecord(raw) ? raw : {};
  const ttRaw = recordValue(source, "turnTimer");
  const specRaw = recordValue(source, "spectator");
  return {
    ok: source.ok === true,
    error: stringValue(source.error),
    error_code: stringValue(source.error_code),
    sessionId: stringValue(source.sessionId),
    resumeToken: stringValue(source.resumeToken),
    rev: stringValue(source.rev),
    unchanged: source.unchanged === true,
    bundle: source.bundle ? normalizeBundle(source.bundle) : undefined,
    mode: stringValue(source.mode),
    session: source.session ? normalizeSessionView(source.session) : undefined,
    events: normalizeEvents(source.events),
    snapshot: stringValue(source.snapshot),
    sessionClosed: source.sessionClosed === true,
    queue: normalizeQueueSnapshot(source.queue),
    queueCounts: normalizeQueueCounts(source.queueCounts),
    turnTimer: ttRaw
      ? {
          active: ttRaw.active === true,
          seat: numberValue(ttRaw, "seat", -1),
          remainingSeconds: numberValue(ttRaw, "remainingSeconds", 0),
          totalSeconds: numberValue(ttRaw, "totalSeconds", 0),
        }
      : undefined,
    spectator: specRaw
      ? {
          code: stringValue(specRaw.code) || "",
          count: numberValue(specRaw, "count", 0),
          closed: specRaw.closed === true,
        }
      : undefined,
  };
}

function normalizeBundle(raw: unknown): SnapshotBundle {
  const source = isRecord(raw) ? raw : {};
  const seriesRaw = recordValue(source, "series");
  return {
    versions: {
      core_api_version: numberValue(recordValue(source, "versions"), "core_api_version", 0),
      protocol_version: numberValue(recordValue(source, "versions"), "protocol_version", 0),
      snapshot_schema_version: numberValue(recordValue(source, "versions"), "snapshot_schema_version", 0),
    },
    mode: stringValue(source.mode) || "idle",
    locale: readLocale(stringValue(source.locale) || null),
    variant: normalizeVariant(source.variant),
    match: source.match ? normalizeMatch(source.match) : undefined,
    lobby: source.lobby ? normalizeLobby(source.lobby) : undefined,
    series: seriesRaw
      ? {
          team0_wins: numberValue(seriesRaw, "team0_wins", 0),
          team1_wins: numberValue(seriesRaw, "team1_wins", 0),
          matches_played: numberValue(seriesRaw, "matches_played", 0),
          target_wins: numberValue(seriesRaw, "target_wins", 2),
          rematch_votes: normalizeNumberArray(seriesRaw.rematch_votes),
          rematch_needed: numberValue(seriesRaw, "rematch_needed", 0) || undefined,
        }
      : undefined,
    ui: normalizeUIState(source.ui),
    connection: normalizeConnection(source.connection),
    diagnostics: normalizeDiagnostics(source.diagnostics),
  };
}

function normalizeMatch(raw: unknown): MatchSnapshot {
  const source = isRecord(raw) ? raw : {};
  return {
    Variant: normalizeVariant(source.Variant),
    CPUProfile: source.CPUProfile ? normalizeCPUProfile(stringValue(source.CPUProfile)) : undefined,
    Players: normalizePlayers(source.Players),
    NumPlayers: numberValue(source, "NumPlayers", 0),
    CurrentHand: normalizeHandState(source.CurrentHand),
    LastTrickCards: normalizePlayedCards(source.LastTrickCards),
    TrickPiles: normalizeTrickPiles(source.TrickPiles),
    MatchPoints: normalizeNumberMap(source.MatchPoints),
    TurnPlayer: numberValue(source, "TurnPlayer", -1),
    CurrentTeamTurn: numberValue(source, "CurrentTeamTurn", -1),
    Logs: normalizeStringArray(source.Logs),
    WinnerTeam: numberValue(source, "WinnerTeam", -1),
    MatchFinished: source.MatchFinished === true,
    CanAskTruco: source.CanAskTruco === true,
    PendingRaiseFor: numberValue(source, "PendingRaiseFor", -1),
    PendingRaiseBy: numberValue(source, "PendingRaiseBy", -1),
    PendingRaiseTo: numberValue(source, "PendingRaiseTo", 0),
    CurrentPlayerIdx: numberValue(source, "CurrentPlayerIdx", -1),
    LastTrickSeq: numberValue(source, "LastTrickSeq", 0),
    LastTrickTeam: numberValue(source, "LastTrickTeam", -1),
    LastTrickWinner: numberValue(source, "LastTrickWinner", -1),
    LastTrickTie: source.LastTrickTie === true,
    LastTrickRound: numberValue(source, "LastTrickRound", 0),
  };
}

function normalizePlayers(raw: unknown): MatchSnapshot["Players"] {
  return normalizeRecordArray(raw).map((player) => ({
    ID: numberValue(player, "ID", -1),
    Name: stringValue(player.Name) || "",
    CPU: player.CPU === true,
    ProvisionalCPU: player.ProvisionalCPU === true,
    Team: numberValue(player, "Team", 0),
    Hand: normalizeCards(player.Hand),
  }));
}

function normalizeCards(raw: unknown): Card[] {
  return normalizeRecordArray(raw).map((card) => ({
    Rank: stringValue(card.Rank) || "",
    Suit: stringValue(card.Suit) || "",
  }));
}

function normalizePlayedCards(raw: unknown): MatchSnapshot["CurrentHand"]["RoundCards"] {
  return normalizeRecordArray(raw).map((played) => ({
    PlayerID: numberValue(played, "PlayerID", -1),
    Card: normalizeCards([played.Card])[0] || { Rank: "", Suit: "" },
    FaceDown: played.FaceDown === true,
  }));
}

function normalizeTrickPiles(raw: unknown): MatchSnapshot["TrickPiles"] {
  return normalizeRecordArray(raw).map((pile) => ({
    Winner: numberValue(pile, "Winner", -1),
    Team: numberValue(pile, "Team", -1),
    Round: numberValue(pile, "Round", 0),
    Cards: normalizePlayedCards(pile.Cards),
  }));
}

function normalizeHandState(raw: unknown): MatchSnapshot["CurrentHand"] {
  const source = isRecord(raw) ? raw : {};
  return {
    Vira: normalizeCards([source.Vira])[0] || { Rank: "", Suit: "" },
    Manilha: stringValue(source.Manilha) || "",
    Stake: numberValue(source, "Stake", 1),
    TrucoByTeam: numberValue(source, "TrucoByTeam", -1),
    RaiseRequester: numberValue(source, "RaiseRequester", -1),
    Dealer: numberValue(source, "Dealer", -1),
    Turn: numberValue(source, "Turn", 0),
    Round: numberValue(source, "Round", 1),
    RoundStart: numberValue(source, "RoundStart", 0),
    RoundCards: normalizePlayedCards(source.RoundCards),
    TrickResults: normalizeNumberArray(source.TrickResults),
    TrickWins: normalizeNumberMap(source.TrickWins),
    WinnerTeam: numberValue(source, "WinnerTeam", -1),
    Finished: source.Finished === true,
    PendingRaiseFor: numberValue(source, "PendingRaiseFor", -1),
    IsMaoDeOnze: source.IsMaoDeOnze === true,
    IsMaoDeFerro: source.IsMaoDeFerro === true,
    MaoDeOnzeTeam: numberValue(source, "MaoDeOnzeTeam", -1),
    MaoDeOnzePending: source.MaoDeOnzePending === true,
  };
}

function normalizeLobby(raw: unknown): NonNullable<SnapshotBundle["lobby"]> {
  const source = isRecord(raw) ? raw : {};
  return {
    variant: normalizeVariant(source.variant),
    invite_key: stringValue(source.invite_key),
    slots: normalizeStringArray(source.slots),
    assigned_seat: numberValue(source, "assigned_seat", -1),
    num_players: numberValue(source, "num_players", 0),
    started: source.started === true,
    host_seat: numberValue(source, "host_seat", -1),
    connected_seats: normalizeBooleanMap(source.connected_seats),
    role: stringValue(source.role),
  };
}

function normalizeUIState(raw: unknown): SnapshotBundle["ui"] {
  const source = isRecord(raw) ? raw : {};
  const actions = recordValue(source, "actions");
  return {
    lobby_slots: normalizeRecordArray(source.lobby_slots).map((slot) => ({
      seat: numberValue(slot, "seat", 0),
      name: stringValue(slot.name),
      status: stringValue(slot.status) || "",
      is_empty: slot.is_empty === true,
      is_local: slot.is_local === true,
      is_host: slot.is_host === true,
      is_connected: slot.is_connected === true,
      is_occupied: slot.is_occupied === true,
      is_provisional_cpu: slot.is_provisional_cpu === true,
      is_permanent_cpu: slot.is_permanent_cpu === true,
      can_vote_host: slot.can_vote_host === true,
      can_request_replacement: slot.can_request_replacement === true,
    })),
    actions: {
      local_player_id: numberValue(actions, "local_player_id", -1),
      local_team: numberValue(actions, "local_team", -1),
      can_play_card: boolValue(actions, "can_play_card", false),
      can_play_face_down: boolValue(actions, "can_play_face_down", false),
      can_ask_or_raise: boolValue(actions, "can_ask_or_raise", false),
      must_respond: boolValue(actions, "must_respond", false),
      can_accept: boolValue(actions, "can_accept", false),
      can_refuse: boolValue(actions, "can_refuse", false),
      can_new_hand: boolValue(actions, "can_new_hand", false),
      can_start_with_cpu: boolValue(actions, "can_start_with_cpu", false),
      can_send_signal: boolValue(actions, "can_send_signal", false),
      can_request_rematch: boolValue(actions, "can_request_rematch", false),
      can_close_session: boolValue(actions, "can_close_session", false),
    },
  };
}

function normalizeConnection(raw: unknown): SnapshotBundle["connection"] {
  const source = isRecord(raw) ? raw : {};
  const networkSource = recordValue(source, "network");
  const lastErrorSource = recordValue(source, "last_error");
  return {
    status: stringValue(source.status) || "",
    is_online: source.is_online === true,
    is_host: source.is_host === true,
    network: networkSource
      ? {
          transport: stringValue(networkSource.transport),
          supported_protocol_versions: normalizeNumberArray(networkSource.supported_protocol_versions),
          negotiated_protocol_version: numberValue(networkSource, "negotiated_protocol_version", 0) || undefined,
          seat_protocol_versions: normalizeNumberMap(networkSource.seat_protocol_versions),
          mixed_protocol_session: networkSource.mixed_protocol_session === true,
        }
      : undefined,
    last_error: lastErrorSource
      ? {
          code: stringValue(lastErrorSource.code) || "",
          message: stringValue(lastErrorSource.message) || "",
        }
      : undefined,
    last_event_sequence: numberValue(source, "last_event_sequence", 0),
  };
}

function normalizeDiagnostics(raw: unknown): SnapshotBundle["diagnostics"] {
  const source = isRecord(raw) ? raw : {};
  return {
    event_backlog: numberValue(source, "event_backlog", 0),
    replay_seed_lo: numberValue(source, "replay_seed_lo", 0) || undefined,
    replay_seed_hi: numberValue(source, "replay_seed_hi", 0) || undefined,
    event_log: normalizeStringArray(source.event_log),
  };
}

function normalizeSessionView(raw: unknown): NonNullable<ApiResult["session"]> {
  const source = isRecord(raw) ? raw : {};
  const networkSource = recordValue(source, "network");
  return {
    mode: stringValue(source.mode),
    variant: normalizeVariant(source.variant),
    inviteKey: stringValue(source.inviteKey),
    numPlayers: numberValue(source, "numPlayers", 0) || undefined,
    assignedSeat: numberValue(source, "assignedSeat", 0) || undefined,
    hostSeat: numberValue(source, "hostSeat", 0) || undefined,
    slots: normalizeStringArray(source.slots),
    connected: normalizeBooleanArray(source.connected),
    started: source.started === true,
    role: stringValue(source.role),
    spectatorCode: stringValue(source.spectatorCode),
    spectatorCount: numberValue(source, "spectatorCount", 0) || undefined,
    network: networkSource
      ? {
          transport: stringValue(networkSource.transport),
          supported_protocol_versions: normalizeNumberArray(networkSource.supported_protocol_versions),
          negotiated_protocol_version: numberValue(networkSource, "negotiated_protocol_version", 0) || undefined,
          seat_protocol_versions: normalizeNumberMap(networkSource.seat_protocol_versions),
          mixed_protocol_session: networkSource.mixed_protocol_session === true,
        }
      : undefined,
  };
}

function normalizeEvents(raw: unknown): RuntimeEvent[] {
  return normalizeRecordArray(raw).map((event) => ({
    kind: stringValue(event.kind) || "system",
    sequence: numberValue(event, "sequence", 0),
    timestamp: stringValue(event.timestamp) || "",
    payload: recordValue(event, "payload") || {},
  }));
}

function normalizeRecordArray(raw: unknown): Array<Record<string, unknown>> {
  return Array.isArray(raw) ? raw.filter(isRecord) : [];
}

function normalizeStringArray(raw: unknown): string[] {
  return Array.isArray(raw) ? raw.filter((value): value is string => typeof value === "string") : [];
}

function normalizeNumberArray(raw: unknown): number[] {
  if (!Array.isArray(raw)) {
    return [];
  }
  return raw
    .map((value) => (typeof value === "number" && Number.isFinite(value) ? value : Number.NaN))
    .filter((value) => Number.isFinite(value));
}

function normalizeBooleanArray(raw: unknown): boolean[] {
  return Array.isArray(raw) ? raw.map((value) => value === true) : [];
}

function normalizeNumberMap(raw: unknown): Record<string, number> {
  const source = isRecord(raw) ? raw : {};
  const out: Record<string, number> = {};
  for (const [key, value] of Object.entries(source)) {
    if (typeof value === "number" && Number.isFinite(value)) {
      out[key] = value;
    }
  }
  return out;
}

function normalizeBooleanMap(raw: unknown): Record<string, boolean> {
  const source = isRecord(raw) ? raw : {};
  const out: Record<string, boolean> = {};
  for (const [key, value] of Object.entries(source)) {
    out[key] = value === true;
  }
  return out;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function recordValue(source: unknown, key: string): Record<string, unknown> | null {
  if (!isRecord(source) || !isRecord(source[key])) {
    return null;
  }
  return source[key];
}

function stringValue(value: unknown): string | undefined {
  return typeof value === "string" ? value : undefined;
}

function numberValue(source: unknown, key: string, fallback: number): number {
  return isRecord(source) && typeof source[key] === "number" && Number.isFinite(source[key]) ? source[key] : fallback;
}

function boolValue(source: unknown, key: string, fallback: boolean): boolean {
  return isRecord(source) && typeof source[key] === "boolean" ? source[key] : fallback;
}

let sseController: StreamController | null = null;
let sseSessionId = "";
let pendingSSEPayload: ApiResult | null = null;

function stopSSEStream(): void {
  pendingSSEPayload = null;
  if (sseController) {
    sseController.stop();
    sseController = null;
    sseSessionId = "";
  }
}

function ensureSSEStream(): void {
  const shouldStream = !state.localWasm
    && Boolean(state.sessionId)
    && (isOnlineMode() || state.spectatorMode || state.queue?.phase === "waiting");
  if (!shouldStream) {
    stopSSEStream();
    return;
  }
  if (sseController && sseSessionId === state.sessionId) {
    return;
  }
  stopSSEStream();
  sseSessionId = state.sessionId;
  sseController = createStreamController({
    sessionId: state.sessionId,
    getLastRev: () => state.lastStateRev,
    onState: (payload) => {
      const normalized = normalizeApiResult(payload);
      if (state.uiFx.trickReveal && state.uiFx.trickReveal.until > Date.now()) {
        pendingSSEPayload = normalized;
        return;
      }
      const prevView = state.viewSig;
      const prevFx = state.fxSig;
      updateStateFromResult(normalized);
      if (computeViewSignature() !== prevView || computeFxSignature() !== prevFx) {
        render();
      }
    },
    onClosed: () => {
      stopSSEStream();
      render();
    },
    onStatusChange: (status) => {
      state.streamStatus = status;
      syncRefreshLoop();
    },
  });
  sseController.start();
}

function updateStateFromResult(result: ApiResult): void {
  if (result.rev) {
    state.lastStateRev = result.rev;
  }
  if (result.resumeToken) {
    saveResumeToken(result.resumeToken);
  }
  if (result.mode === "spectator" || result.spectator) {
    state.spectatorMode = true;
    if (result.spectator?.code) {
      state.spectatorCode = result.spectator.code;
    }
    if (typeof result.spectator?.count === "number") {
      state.spectatorCount = result.spectator.count;
    }
  }
  if (result.session?.spectatorCode) {
    state.spectatorCode = result.session.spectatorCode;
    state.spectatorCount = result.session.spectatorCount || 0;
  }
  if (result.turnTimer !== undefined) {
    state.turnTimer = result.turnTimer || null;
    state.turnTimerReceivedAt = Date.now();
  }
  const previousMatch = state.bundle?.match;
  const previousLobbyOccupied = occupiedLobbySeats(state.bundle?.lobby?.slots);
  const seenSequences = new Set(state.events.map((event) => event.sequence));
  const freshEventKinds = (result.events || [])
    .filter((event) => !seenSequences.has(event.sequence))
    .map((event) => event.kind);

  if (result.bundle) {
    state.bundle = result.bundle;
    state.locale = result.bundle.locale || state.locale;
    document.documentElement.lang = state.locale === "en-US" ? "en" : "pt-BR";
    localStorage.setItem(LOCALE_KEY, state.locale);
    // Host started: remember match_started until the snapshot lands, and
    // drag everyone (even someone reading the tutorial in the lobby) to
    // the table as soon as the match is present. No click required.
    state.matchStartedSeen = nextMatchStartedSeen(state.matchStartedSeen, state.bundle, freshEventKinds);
    if (state.bundle.match) {
      state.tutorialOpen = false;
      state.privacyOpen = false;
    }
  }

  if (result.queue) {
    state.queue = nextQueueUIState(state.queue, result.queue);
  }

  if (result.events) {
    mergeEvents(result.events);
  }

  if (result.error) {
    state.error = result.error;
  }

  trackMatchChange(state.bundle?.match);
  // Someone sat down at the table: a soft two-note hello in the lobby.
  if (
    previousLobbyOccupied > 0
    && occupiedLobbySeats(state.bundle?.lobby?.slots) > previousLobbyOccupied
    && !state.bundle?.match
  ) {
    tableSounds.play({ kind: "join" });
  }
  updateVisualFx(previousMatch, state.bundle?.match, result.events || []);
}

function mergeEvents(incoming: RuntimeEvent[]): void {
  if (incoming.length === 0) {
    return;
  }
  const seen = new Set(state.events.map((event) => event.sequence));
  const fresh = incoming.filter((event) => !seen.has(event.sequence));
  if (fresh.length === 0) {
    return;
  }
  for (const ev of fresh) {
    if (ev.kind === "partner_signal" && ev.payload) {
      const seat = Number(ev.payload.seat ?? -1);
      const sig = String(ev.payload.signal || "");
      const caught = Boolean(ev.payload.caught);
      const text = signalBadgeLabel(sig, caught, state.locale);
      if (text) {
        state.activeSignalBadge = { seat, text, caught, until: Date.now() + 3500 };
        window.setTimeout(() => {
          if (state.activeSignalBadge && state.activeSignalBadge.until <= Date.now()) {
            state.activeSignalBadge = null;
            render();
          }
        }, 3600);
      }
    }
  }
  if (
    currentView() === "game" &&
    !state.drawerOpen &&
    fresh.some((event) =>
      event.kind === "chat" ||
      event.kind === "replacement_invite" ||
      event.kind === "failover_promoted" ||
      event.kind === "failover_rejoined" ||
      event.kind === "error"
    )
  ) {
    state.hasUnreadDrawer = true;
  }
  state.events = [...state.events, ...fresh]
    .sort((a, b) => a.sequence - b.sequence)
    .slice(-EVENT_LIMIT);
}

function occupiedLobbySeats(slots: string[] | undefined): number {
  return (slots || []).filter((slot) => slot.trim() !== "").length;
}

function matchSignature(match: MatchSnapshot | undefined): string {
  if (!match) {
    return "";
  }
  return JSON.stringify([
    match.Variant || "",
    match.TurnPlayer,
    match.CurrentHand.Round,
    match.CurrentHand.RoundCards.length,
    match.CurrentHand.TrickResults,
    match.CurrentHand.Stake,
    match.PendingRaiseFor,
    match.MatchPoints,
    match.MatchFinished,
    match.LastTrickSeq,
    match.CurrentHand.Vira.Rank,
    match.CurrentHand.Vira.Suit,
    match.Logs.length,
  ]);
}

function trackMatchChange(nextMatch: MatchSnapshot | undefined): void {
  const sig = matchSignature(nextMatch);
  if (sig !== state.lastMatchSig) {
    state.lastMatchSig = sig;
    state.lastMatchChangeAt = Date.now();
  }
}

function resetClientMatchState(fullReset: boolean): void {
  pollAbortController?.abort();
  pollAbortController = null;
  window.clearTimeout(refreshTimer);
  refreshTimer = 0;
  window.clearTimeout(fxTimer);
  fxTimer = 0;
  window.clearTimeout(shakeTimeout);
  shakeTimeout = 0;
  window.clearTimeout(pulseTimeout);
  pulseTimeout = 0;
  state.lastMatchSig = "";
  state.lastMatchChangeAt = 0;
  state.matchStartedSeen = false;
  state.queue = null;
  state.hasUnreadDrawer = false;
  state.uiFx.trickReveal = null;
  state.uiFx.pendingHandBanner = null;
  state.uiFx.scoreAnim = null;
  state.uiFx.stakeAnim = null;
  state.uiFx.callTransition = null;
  state.uiFx.turnHandoffUntil = 0;
  state.uiFx.animatedViraKey = "";
  state.uiFx.lastRaiseSignal = "";
  state.uiFx.lastMao11Key = "";
  state.uiFx.lastMaoFerroKey = "";
  state.uiFx.prevTrickResults = [];
  state.uiFx.announcement = null;
  state.uiFx.trucoCall = null;
  state.uiFx.confetti = null;
  state.uiFx.animatedCardKeys.clear();
  if (fullReset) {
    state.events = [];
    state.drawerOpen = false;
    state.openAgentPanel = false;
  }
}

function clearSession(): void {
  sessionEpoch += 1;
  state.sessionId = "";
  state.lastStateRev = "";
  consecutivePollFailures = 0;
  sessionStorage.removeItem(SESSION_KEY);
  state.bundle = null;
  resetClientMatchState(true);
}

function flushPendingVisualHold(): void {
  if (state.uiFx.trickReveal) {
    state.uiFx.trickReveal = null;
  }
  if (pendingSSEPayload) {
    const queued = pendingSSEPayload;
    pendingSSEPayload = null;
    updateStateFromResult(queued);
  }
  if (state.uiFx.pendingHandBanner) {
    const banner = state.uiFx.pendingHandBanner;
    state.uiFx.pendingHandBanner = null;
    showAnnouncement(banner.title, banner.sub, banner.kind, banner.durationMs);
    if (banner.confettiMs > 0) {
      triggerConfetti(banner.confettiMs, 1);
    }
    if (banner.scoreAnim) {
      triggerScoreAnim(banner.scoreAnim.side, banner.scoreAnim.from, banner.scoreAnim.to, banner.scoreAnim.delta);
    }
  }
}

function scheduleFxRefresh(): void {
  window.clearTimeout(fxTimer);
  const now = Date.now();

  if (state.uiFx.trickReveal && state.uiFx.trickReveal.until <= now) {
    state.uiFx.trickReveal = null;
    if (state.uiFx.pendingHandBanner) {
      const banner = state.uiFx.pendingHandBanner;
      state.uiFx.pendingHandBanner = null;
      showAnnouncement(banner.title, banner.sub, banner.kind, banner.durationMs);
      if (banner.confettiMs > 0) {
        triggerConfetti(banner.confettiMs, 1);
      }
      if (banner.scoreAnim) {
        triggerScoreAnim(banner.scoreAnim.side, banner.scoreAnim.from, banner.scoreAnim.to, banner.scoreAnim.delta);
      }
    }
  }

  if (state.uiFx.scoreAnim && state.uiFx.scoreAnim.until <= now) {
    state.uiFx.scoreAnim = null;
  }
  if (state.uiFx.stakeAnim && state.uiFx.stakeAnim.until <= now) {
    state.uiFx.stakeAnim = null;
  }
  if (state.uiFx.callTransition && state.uiFx.callTransition.until <= now) {
    state.uiFx.callTransition = null;
  }
  if (state.uiFx.turnHandoffUntil > 0 && state.uiFx.turnHandoffUntil <= now) {
    state.uiFx.turnHandoffUntil = 0;
  }

  if (state.uiFx.trucoCall && state.uiFx.trucoCall.until <= now) {
    state.uiFx.trucoCall = null;
  }
  if (state.uiFx.announcement && state.uiFx.announcement.until <= now) {
    state.uiFx.announcement = null;
  }
  if (state.uiFx.confetti && state.uiFx.confetti.until <= now) {
    state.uiFx.confetti = null;
  }

  const deadlines = [
    state.uiFx.trickReveal?.until || 0,
    state.uiFx.trucoCall?.until || 0,
    state.uiFx.announcement?.until || 0,
    state.uiFx.confetti?.until || 0,
    state.uiFx.scoreAnim?.until || 0,
    state.uiFx.stakeAnim?.until || 0,
    state.uiFx.callTransition?.until || 0,
    state.uiFx.turnHandoffUntil || 0,
  ].filter((time) => time > now);

  if (deadlines.length === 0) {
    return;
  }
  const nextExpiry = Math.min(...deadlines);
  fxTimer = window.setTimeout(() => render(), Math.max(24, nextExpiry - now + 20));
}

function currentView(): DisplayView {
  const view = resolveView(state.bundle, state.matchStartedSeen);
  if (state.privacyOpen && view !== "game") {
    return "privacy";
  }
  if (state.tutorialOpen && view !== "game") {
    return "tutorial";
  }
  // The public-queue waiting screen replaces setup while queued; a formed
  // table (lobby/starting/game) always wins over it.
  if (view === "setup" && state.queue) {
    return "queue";
  }
  if (
    shouldShowInviteGate({
      resolvedView: view,
      pendingInvite: state.pendingInvite,
      agentMode: state.agentMode,
      privacyOpen: state.privacyOpen,
      tutorialOpen: state.tutorialOpen,
      queueActive: Boolean(state.queue),
    })
  ) {
    return "invite";
  }
  return view;
}

/** Variant of a match snapshot (authoritative during play). */
function matchVariant(match: MatchSnapshot): GameVariant {
  return normalizeVariant(match.Variant ?? state.bundle?.variant);
}

/** Variant to label the current screen with (table variant in lobby/game). */
function screenVariant(): GameVariant {
  const view = resolveView(state.bundle, state.matchStartedSeen);
  if (view === "lobby" || view === "starting" || view === "game") {
    return bundleVariant(state.bundle);
  }
  return state.queue?.variant ?? state.variant;
}

function isOnlineMode(): boolean {
  const mode = state.bundle?.mode || "";
  return mode.startsWith("host_") || mode.startsWith("client_");
}

function activeDisplayMatch(): MatchSnapshot | undefined {
  const liveMatch = state.bundle?.match;
  if (!liveMatch) {
    return undefined;
  }
  const now = Date.now();
  const reveal = state.uiFx.trickReveal;
  if (reveal && reveal.until > now && reveal.holdMatch) {
    return reveal.holdMatch;
  }
  return liveMatch;
}

function animateScoreChange(container: HTMLElement, team: string, prevScoreStr: string | undefined | null): void {
  const el = container.querySelector<HTMLElement>(`[data-team="${team}"] [data-score]`);
  if (!el) return;
  const current = el.getAttribute("data-score");
  if (!prevScoreStr || !current || prevScoreStr === current) return;
  el.classList.add("score-updating");
  el.addEventListener("animationend", () => el.classList.remove("score-updating"), { once: true });
}

function render(): void {
  scheduleFxRefresh();

  const view = currentView();
  const nextViewSig = computeViewSignature();
  const nextFxSig = computeFxSignature();

  if (nextViewSig !== state.viewSig) {
    const focusState = captureFocusState();
    const detailsState = captureDetailsState();
    const prevUsScore = viewLayer.querySelector('[data-team="us"] [data-score]')?.getAttribute("data-score");
    const prevThemScore = viewLayer.querySelector('[data-team="them"] [data-score]')?.getAttribute("data-score");

    viewLayer.className = `page-shell page-shell-${view === "starting" ? "lobby" : view}`;
    viewLayer.innerHTML = renderAppContent();

    animateScoreChange(viewLayer, "us", prevUsScore);
    animateScoreChange(viewLayer, "them", prevThemScore);
    syncModalAccessibility();
    restoreFocusState(focusState);
    restoreDetailsState(detailsState);
    syncLiveAnnouncements();
    state.viewSig = nextViewSig;
    state.lastRenderedView = view;
    scrollEventFeeds();
  }

  if (nextFxSig !== state.fxSig) {
    fxLayer.innerHTML = renderFxLayers();
    state.fxSig = nextFxSig;
  }

  updateAgentStateScript();
  updatePerfTelemetry();
  syncRefreshLoop();
}

function captureDetailsState(): Record<string, boolean> {
  const open: Record<string, boolean> = {};
  for (const details of viewLayer.querySelectorAll<HTMLDetailsElement>("details[data-details-key]")) {
    open[details.dataset.detailsKey || ""] = details.open;
  }
  return open;
}

function restoreDetailsState(open: Record<string, boolean>): void {
  for (const details of viewLayer.querySelectorAll<HTMLDetailsElement>("details[data-details-key]")) {
    const key = details.dataset.detailsKey || "";
    if (key in open) {
      details.open = open[key];
    }
  }
}

function scrollEventFeeds(): void {
  for (const feed of viewLayer.querySelectorAll<HTMLElement>(".event-feed")) {
    feed.scrollTop = feed.scrollHeight;
  }
}

interface FocusState {
  selector: string;
  value?: string;
  isTextValue: boolean;
  selectionStart: number | null;
  selectionEnd: number | null;
}

function getFocusableElements(container: HTMLElement): HTMLElement[] {
  return Array.from(
    container.querySelectorAll<HTMLElement>(
      'a[href], button:not([disabled]), input:not([disabled]):not([type="hidden"]), select:not([disabled]), textarea:not([disabled]), summary, [tabindex]:not([tabindex="-1"])',
    ),
  ).filter((el) => el.offsetParent !== null || el === document.activeElement);
}

function focusViewHeading(): void {
  const heading = viewLayer.querySelector<HTMLElement>("h1, h2");
  if (!heading) {
    return;
  }
  heading.setAttribute("tabindex", "-1");
  heading.focus({ preventScroll: true });
}

function restorePendingOpenerFocus(): void {
  if (!pendingFocusRestoreSelector) {
    return;
  }
  const sel = pendingFocusRestoreSelector;
  pendingFocusRestoreSelector = null;
  const opener = viewLayer.querySelector<HTMLElement>(sel);
  opener?.focus({ preventScroll: true });
}

function syncModalAccessibility(): void {
  const dialog = viewLayer.querySelector<HTMLElement>('[role="dialog"][aria-modal="true"]');
  const bgNodes = viewLayer.querySelectorAll<HTMLElement>(".game-topbar, .game-main-column");
  for (const bg of bgNodes) {
    if (dialog) {
      bg.setAttribute("inert", "");
    } else {
      bg.removeAttribute("inert");
    }
  }
  const dialogKey = dialog ? (dialog.id || dialog.getAttribute("aria-labelledby") || "dialog") : "";
  if (dialog && dialogKey !== lastOverlayFocusKey) {
    lastOverlayFocusKey = dialogKey;
    const focusables = getFocusableElements(dialog);
    const preferred = dialog.querySelector<HTMLElement>("[data-dialog-initial-focus]") || focusables[0] || dialog;
    if (preferred === dialog) {
      dialog.setAttribute("tabindex", "-1");
    }
    preferred.focus({ preventScroll: true });
  } else if (!dialog) {
    lastOverlayFocusKey = "";
  }
}

function syncLiveAnnouncements(): void {
  if (state.error) {
    announceSR(state.error, true);
  }
  const match = activeDisplayMatch();
  if (currentView() === "game" && match) {
    const urgent = viewLayer.querySelector<HTMLElement>(".call-banner-urgent");
    if (urgent?.textContent) {
      announceSR(urgent.textContent.replace(/\s+/g, " "), true);
    } else {
      const statusText = viewLayer.querySelector<HTMLElement>(".hand-status")?.textContent?.replace(/\s+/g, " ") || "";
      if (statusText) {
        announceSR(statusText, false);
      }
    }
  }
}

function selectorForFocusable(active: HTMLElement): string | null {
  if (active.id) {
    return `#${CSS.escape(active.id)}`;
  }
  const focusKey = active.getAttribute("data-focus-key");
  if (focusKey) {
    return `[data-focus-key="${CSS.escape(focusKey)}"]`;
  }
  if (active instanceof HTMLInputElement && (active.type === "radio" || active.type === "checkbox") && active.name) {
    const formId = active.closest("form")?.getAttribute("data-form-id");
    const base = `input[type="${active.type}"][name="${CSS.escape(active.name)}"][value="${CSS.escape(active.value)}"]`;
    return formId ? `form[data-form-id="${CSS.escape(formId)}"] ${base}` : base;
  }
  if (active instanceof HTMLInputElement || active instanceof HTMLTextAreaElement || active instanceof HTMLSelectElement) {
    const formId = active.closest("form")?.getAttribute("data-form-id");
    if (formId && active.name) {
      return `form[data-form-id="${CSS.escape(formId)}"] [name="${CSS.escape(active.name)}"]`;
    }
    if (active.name) {
      return `[name="${CSS.escape(active.name)}"]`;
    }
    if (active.dataset.agentName === "true") {
      return '[data-agent-name="true"]';
    }
    if (active.dataset.agentRole === "true") {
      return '[data-agent-role="true"]';
    }
    return null;
  }
  for (const attr of [
    "data-online-tab",
    "data-agent-tab",
    "data-tutorial-lang",
    "data-privacy-lang",
    "data-tutorial-scroll",
    "data-switch-variant",
    "data-open-tutorial",
    "data-close-tutorial",
    "data-open-privacy",
    "data-close-privacy",
    "data-toggle-agent-setup",
    "data-dismiss-invite",
    "data-queue-back",
    "data-boot-retry",
    "data-dismiss-error",
  ]) {
    const val = active.getAttribute(attr);
    if (val !== null) {
      return `[${attr}="${CSS.escape(val)}"]`;
    }
  }
  if (active.hasAttribute("data-toggle-drawer")) {
    return active.classList.contains("topbar-drawer-btn")
      ? '.topbar-drawer-btn[data-toggle-drawer="true"]'
      : '.game-drawer [data-toggle-drawer="true"]';
  }
  const formId = active.closest("form")?.getAttribute("data-form-id");
  if (formId && active instanceof HTMLButtonElement) {
    return `form[data-form-id="${CSS.escape(formId)}"] button[type="${CSS.escape(active.type || "submit")}"]`;
  }
  const detailsKey = active.closest("details")?.getAttribute("data-details-key");
  if (detailsKey && active.tagName === "SUMMARY") {
    return `details[data-details-key="${CSS.escape(detailsKey)}"] > summary`;
  }
  return null;
}

function captureFocusState(): FocusState | null {
  const active = document.activeElement;
  if (!(active instanceof HTMLElement) || !viewLayer.contains(active)) {
    return null;
  }
  const selector = selectorForFocusable(active);
  if (!selector) {
    return null;
  }
  const isTextInput =
    (active instanceof HTMLInputElement &&
      active.type !== "radio" &&
      active.type !== "checkbox" &&
      active.type !== "button" &&
      active.type !== "submit" &&
      active.type !== "hidden") ||
    active instanceof HTMLTextAreaElement;
  const isSelect = active instanceof HTMLSelectElement;
  let selectionStart: number | null = null;
  let selectionEnd: number | null = null;
  if (isTextInput) {
    try {
      selectionStart = active.selectionStart;
      selectionEnd = active.selectionEnd;
    } catch {
      selectionStart = null;
      selectionEnd = null;
    }
  }
  return {
    selector,
    value: isTextInput || isSelect ? active.value : undefined,
    isTextValue: isTextInput || isSelect,
    selectionStart,
    selectionEnd,
  };
}

function restoreFocusState(stateToRestore: FocusState | null): void {
  if (!stateToRestore) {
    return;
  }
  // Do not pull focus out of a newly opened modal dialog.
  const dialog = viewLayer.querySelector<HTMLElement>('[role="dialog"][aria-modal="true"]');
  const next = viewLayer.querySelector<HTMLElement>(stateToRestore.selector);
  if (!next || (dialog && !dialog.contains(next))) {
    return;
  }
  if (
    stateToRestore.isTextValue &&
    stateToRestore.value !== undefined &&
    (next instanceof HTMLInputElement || next instanceof HTMLTextAreaElement || next instanceof HTMLSelectElement) &&
    next.value !== stateToRestore.value
  ) {
    next.value = stateToRestore.value;
  }
  next.focus({ preventScroll: true });
  if (
    (next instanceof HTMLInputElement || next instanceof HTMLTextAreaElement) &&
    stateToRestore.selectionStart !== null &&
    stateToRestore.selectionEnd !== null
  ) {
    try {
      next.setSelectionRange(stateToRestore.selectionStart, stateToRestore.selectionEnd);
    } catch {
      // input types that do not support selection ranges
    }
  }
}

const ICON_ARROW_RIGHT = `<svg class="ui-icon" viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M5 12h14"/><path d="m12 5 7 7-7 7"/></svg>`;
const ICON_ARROW_UP_RIGHT = `<svg class="ui-icon" viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M7 7h10v10"/><path d="M7 17 17 7"/></svg>`;
const ICON_BOOK = `<svg class="ui-icon" viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 7v14"/><path d="M3 18a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1h5a4 4 0 0 1 4 4 4 4 0 0 1 4-4h5a1 1 0 0 1 1 1v13a1 1 0 0 1-1 1h-6a3 3 0 0 0-3 3 3 3 0 0 0-3-3z"/></svg>`;
const ICON_CHECK = `<svg class="ui-icon" viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M20 6 9 17l-5-5"/></svg>`;
const ICON_GAMEPAD = `<svg class="ui-icon" viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><line x1="6" x2="10" y1="11" y2="11"/><line x1="8" x2="8" y1="9" y2="13"/><line x1="15" x2="15.01" y1="12" y2="12"/><line x1="18" x2="18.01" y1="10" y2="10"/><path d="M17.32 5H6.68a4 4 0 0 0-3.978 3.59c-.006.052-.01.101-.017.152C2.604 9.416 2 14.456 2 16a3 3 0 0 0 3 3c1 0 1.5-.5 2-1l1.414-1.414A2 2 0 0 1 9.828 16h4.344a2 2 0 0 1 1.414.586L17 18c.5.5 1 1 2 1a3 3 0 0 0 3-3c0-1.545-.604-6.584-.685-7.258-.007-.05-.011-.1-.017-.151A4 4 0 0 0 17.32 5z"/></svg>`;
const ICON_USERS = `<svg class="ui-icon" viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M22 21v-2a4 4 0 0 0-3-3.87"/><path d="M16 3.13a4 4 0 0 1 0 7.75"/></svg>`;
const ICON_ZAP = `<svg class="ui-icon" viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4 14a1 1 0 0 1-.78-1.63l9.9-10.2a.5.5 0 0 1 .86.46l-1.92 6.02A1 1 0 0 0 13 10h7a1 1 0 0 1 .78 1.63l-9.9 10.2a.5.5 0 0 1-.86-.46l1.92-6.02A1 1 0 0 0 11 14z"/></svg>`;
const ICON_SHIELD = `<svg class="ui-icon" viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z"/><path d="m9 12 2 2 4-4"/></svg>`;
const ICON_GLOBE = `<svg class="ui-icon" viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="12" r="10"/><path d="M12 2a14.5 14.5 0 0 0 0 20 14.5 14.5 0 0 0 0-20"/><path d="M2 12h20"/></svg>`;
const ICON_BOT = `<svg class="ui-icon" viewBox="0 0 24 24" width="21" height="21" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 8V4H8"/><rect width="16" height="12" x="4" y="8" rx="2"/><path d="M2 14h2"/><path d="M20 14h2"/><path d="M15 13v2"/><path d="M9 13v2"/></svg>`;
const ICON_HEART = `<svg class="ui-icon" viewBox="0 0 24 24" width="14" height="14" fill="currentColor" aria-hidden="true"><path d="M19 14c1.49-1.46 3-3.21 3-5.5A5.5 5.5 0 0 0 16.5 3c-1.76 0-3 .5-4.5 2-1.5-1.5-2.74-2-4.5-2A5.5 5.5 0 0 0 2 8.5c0 2.3 1.5 4.05 3 5.5l7 7Z"/></svg>`;
const ICON_SPARKLES = `<svg class="ui-icon" viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M9.937 15.5A2 2 0 0 0 8.5 14.063l-6.135-1.582a.5.5 0 0 1 0-.962L8.5 9.936A2 2 0 0 0 9.937 8.5l1.582-6.135a.5.5 0 0 1 .963 0L14.063 8.5A2 2 0 0 0 15.5 9.937l6.135 1.581a.5.5 0 0 1 0 .964L15.5 14.063a2 2 0 0 0-1.437 1.437l-1.582 6.135a.5.5 0 0 1-.963 0z"/></svg>`;
const ICON_LINK = `<svg class="ui-icon" viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71"/><path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71"/></svg>`;
const ICON_SWORDS = `<svg class="ui-icon" viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><polyline points="14.5 17.5 3 6 3 3 6 3 17.5 14.5"/><line x1="13" x2="19" y1="19" y2="13"/><line x1="16" x2="20" y1="16" y2="20"/><line x1="19" x2="21" y1="21" y2="19"/><polyline points="14.5 6.5 18 3 21 3 21 6 17.5 9.5"/><line x1="5" x2="9" y1="14" y2="18"/><line x1="7" x2="4" y1="17" y2="20"/><line x1="3" x2="5" y1="19" y2="21"/></svg>`;

const ICON_VOLUME_ON = `<svg class="ui-icon" viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M11 5 6 9H2v6h4l5 4z"/><path d="M15.5 8.5a5 5 0 0 1 0 7"/><path d="M18.5 5.5a9.4 9.4 0 0 1 0 13"/></svg>`;
const ICON_VOLUME_OFF = `<svg class="ui-icon" viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M11 5 6 9H2v6h4l5 4z"/><line x1="22" x2="16" y1="9" y2="15"/><line x1="16" x2="22" y1="9" y2="15"/></svg>`;

function renderSoundToggle(extraClass = ""): string {
  const label = state.soundOn ? t("sound_on") : t("sound_off");
  return `<button type="button" class="sound-toggle-btn${extraClass ? ` ${extraClass}` : ""}" data-toggle-sound="true" aria-pressed="${state.soundOn ? "true" : "false"}" aria-label="${escapeHtml(t("sound_toggle_label"))}: ${escapeHtml(label)}" title="${escapeHtml(label)}">${state.soundOn ? ICON_VOLUME_ON : ICON_VOLUME_OFF}<span class="sound-toggle-text">${escapeHtml(label)}</span></button>`;
}

function renderPlayingCardArt(rank: string, suit: string, extraClass: string): string {
  const isRed = suit === "♥" || suit === "♦";
  return `
    <div class="playing-card${isRed ? " red-suit" : ""} ${extraClass}">
      <span class="card-corner">${rank}<small>${suit}</small></span>
      <span class="card-suit">${suit}</span>
      <span class="card-corner bottom">${rank}<small>${suit}</small></span>
    </div>`;
}

function renderSiteBrand(href = "#jogar"): string {
  return `
    <a class="brand" href="${href}" aria-label="Truco">
      <span class="brand-icon" aria-hidden="true">♣</span>
      <span>truco<span class="brand-dot">.</span></span>
      <span class="edition">${escapeHtml(t("app_stamp"))}</span>
    </a>`;
}

function renderNetModePill(surface: "light" | "game" = "light"): string {
  if (!netModeUX.show2GBadge) {
    return "";
  }
  const label = t("net_mode_2g_badge");
  const title = t("net_mode_2g_title");
  return `<span class="net-mode-pill net-mode-pill-${surface}" role="status" title="${escapeHtml(title)}" aria-label="${escapeHtml(title)}"><span class="net-mode-dot" aria-hidden="true"></span><span>${escapeHtml(label)}</span></span>`;
}

function renderNetModeNotice(): string {
  if (activeNetModeNotice(netModeUX, Date.now()) !== "restored_standard") {
    return "";
  }
  return `<div class="net-mode-toast" role="status" aria-live="polite"><span class="net-mode-toast-dot" aria-hidden="true"></span><span>${escapeHtml(t("net_mode_restored_notice"))}</span></div>`;
}

function renderLocaleForm(locale: LocaleCode, busy: boolean, selectId = "locale-select"): string {
  return `
    <form class="locale-card locale-pill" data-api-action="setLocale" data-form-id="setLocale">
      <label class="sr-only" for="${selectId}">${escapeHtml(t("locale_label"))}</label>
      ${ICON_GLOBE}
      <select id="${selectId}" name="locale" ${busy ? "disabled" : ""}>
        ${localeOptions(locale)}
      </select>
    </form>`;
}

function renderAppContent(): string {
  const locale = state.locale;
  const busy = state.busyForm !== "";
  const view = currentView();
  const banner = state.error
    ? `<section class="runtime-banner" role="alert">
        <span>${escapeHtml(state.error)}</span>
        <button type="button" class="banner-dismiss" data-dismiss-error="true" aria-label="${escapeHtml(t("banner_close"))}">×</button>
      </section>`
    : "";
  const chrome = view === "game" || view === "tutorial" || view === "privacy" || view === "invite" ? "" : `
        <header class="site-header hero-card">
          <div class="site-brand-group">
            ${renderSiteBrand(view === "setup" ? "#jogar" : "#")}
            ${renderNetModePill("light")}
          </div>
          <nav class="site-nav" aria-label="${escapeHtml(t("setup_title"))}">
            <button type="button" class="nav-rules-btn" data-open-tutorial="true">
              ${ICON_BOOK}
              <span>${escapeHtml(t("nav_how_to_play"))}</span>
              ${ICON_ARROW_UP_RIGHT}
            </button>
            <span class="nav-divider" aria-hidden="true"></span>
            ${renderSoundToggle()}
            ${renderLocaleForm(locale, busy, "locale-select")}
          </nav>
        </header>`;

  const overlay2GStrip = (view === "tutorial" || view === "privacy") && netModeUX.show2GBadge
    ? `<div class="net-mode-overlay-strip">${renderNetModePill("light")}</div>`
    : "";
  const netNotice = renderNetModeNotice();

  const footer = view === "game" || view === "privacy" ? "" : `
      <footer class="app-footer">
        <span class="footer-brand"><span aria-hidden="true">♣</span> truco<span class="brand-dot" aria-hidden="true">.</span></span>
        <span class="footer-tagline">${escapeHtml(t("footer_tagline"))}</span>
        <div class="footer-meta">
          <button type="button" class="app-footer-link" data-open-privacy="true">${escapeHtml(t("privacy_link"))}</button>
          <span class="footer-sep" aria-hidden="true">·</span>
          <span class="footer-love">${escapeHtml(t("footer_classic"))} ${ICON_HEART}</span>
        </div>
      </footer>`;
  return `
    <div class="app-shell app-shell-${view === "starting" ? "lobby" : view}">
      <a class="skip-link" href="#main-content">${escapeHtml(t("a11y_skip_to_content"))}</a>
      ${netNotice}
      ${chrome}
      <main id="main-content" class="app-main" tabindex="-1">
        ${overlay2GStrip}
        ${banner}
        ${renderView()}
      </main>
      ${footer}
    </div>
  `;
}

function bootStageLabel(id: BootStageId): string {
  return t(`boot_stage_${id}`);
}

function renderBootProgress(): string {
  const boot = state.boot;
  const percent = bootPercent(boot);
  const current = currentBootStage(boot);
  const failed = boot.failedStage !== null;
  const stageItems = boot.stages.map((entry) => {
    const icon = entry.status === "done" || entry.status === "skipped"
      ? "\u2713"
      : entry.status === "failed"
        ? "!"
        : entry.status === "active"
          ? "\u25cf"
          : "\u25cb";
    const note = entry.status === "skipped" ? ` <small>(${escapeHtml(t("boot_stage_skipped"))})</small>` : "";
    return `<li class="boot-step boot-step-${entry.status}"><span class="boot-step-icon" aria-hidden="true">${icon}</span><span>${escapeHtml(bootStageLabel(entry.id))}${note}</span></li>`;
  }).join("");
  const headline = failed ? t("boot_failed_title") : bootStageLabel(current);
  const failure = failed
    ? `<p class="boot-failure" role="alert">
        <strong>${escapeHtml(t("boot_failed_stage", bootStageLabel(boot.failedStage as BootStageId)))}</strong>
        <span>${escapeHtml(boot.error.startsWith("boot stage timed out") ? t("boot_timeout") : boot.error)}</span>
        <span>${escapeHtml(t("boot_failed_hint"))}</span>
      </p>
      <button type="button" class="primary-button boot-retry-button" data-boot-retry="true">${escapeHtml(t("boot_retry"))}</button>`
    : "";
  return `<section class="surface-card loading-card boot-card" aria-label="${escapeHtml(t("boot_title"))}">
    <div class="boot-head">
      <h1 class="boot-headline" aria-live="polite">${escapeHtml(headline)}</h1>
      <div class="boot-head-meta">
        ${renderNetModePill("light")}
        <span class="boot-percent">${percent}%</span>
      </div>
    </div>
    <div class="boot-track">
      <div class="boot-fill${failed ? " boot-fill-failed" : ""}" role="progressbar" aria-valuemin="0" aria-valuemax="100" aria-valuenow="${percent}" aria-label="${escapeHtml(headline)}" style="width: ${percent}%"></div>
    </div>
    <ol class="boot-steps">${stageItems}</ol>
    ${failure}
  </section>`;
}

function renderView(): string {
  // Boot card (with per-stage retry) until the first table is ready. A failed
  // stage must keep showing the card even if a partial bundle already landed
  // (agent auto-join sets the bundle before its snapshot): otherwise the table
  // would render with no error and no retry.
  if (!state.initialized && (!state.bundle || state.boot.failedStage !== null)) {
    return renderBootProgress();
  }

  switch (currentView()) {
    case "tutorial":
      return renderTutorial(state.tutorialLang, screenVariant(), {
        title: t("tutorial_title"),
        back: t("tutorial_back"),
      });
    case "privacy":
      return renderPrivacy(state.privacyLang, {
        title: translate(state.privacyLang, "privacy_title"),
        back: translate(state.privacyLang, "tutorial_back"),
      });
    case "lobby":
    case "starting":
      return renderLobby();
    case "queue":
      return renderQueue();
    case "invite":
      return renderInviteGate();
    case "game":
      return renderGame();
    default:
      return renderSetup();
  }
}

function renderPublicQueueBadge(numPlayers: 2 | 4): string {
  const count = queueCountFor(state.queueCounts, state.variant, numPlayers);
  if (count <= 0) {
    return `<span class="queue-live-badge queue-live-badge-idle">${escapeHtml(t("queue_live_empty"))}</span>`;
  }
  const missing = missingPlayersToStart(count, numPlayers);
  if (missing === 1) {
    return `<span class="queue-live-badge queue-live-badge-hot"><i class="live-dot" aria-hidden="true"></i>${escapeHtml(t("queue_live_instant", count))}</span>`;
  }
  return `<span class="queue-live-badge queue-live-badge-active"><i class="live-dot" aria-hidden="true"></i>${escapeHtml(t("queue_live_missing", count, missing))}</span>`;
}

function renderPlayerCountToggle(
  scope: "offline" | "online" | "public" | "agent-solo",
  selected: 2 | 4,
  legendText = t("setup_players"),
): string {
  const showLiveCounts = scope === "public" && state.queueCounts !== null;
  return `
    <fieldset class="format-fieldset">
      <legend class="field-label">${escapeHtml(legendText)}</legend>
      <div class="format-toggle-grid">
        <label class="format-option">
          <input type="radio" name="numPlayers" value="2" data-players-scope="${scope}"${selected === 2 ? " checked" : ""}>
          <span class="format-option-card">
            <span class="format-card-top">
              <span class="radio-dot" aria-hidden="true"><span></span></span>
              <span class="format-card-title">${ICON_GAMEPAD}<strong>${escapeHtml(t("setup_players_2_short"))}</strong></span>
            </span>
            <small>${escapeHtml(t("setup_players_2_sub"))}</small>
            ${showLiveCounts ? renderPublicQueueBadge(2) : ""}
          </span>
        </label>
        <label class="format-option">
          <input type="radio" name="numPlayers" value="4" data-players-scope="${scope}"${selected === 4 ? " checked" : ""}>
          <span class="format-option-card">
            <span class="format-card-top">
              <span class="radio-dot" aria-hidden="true"><span></span></span>
              <span class="format-card-title">${ICON_USERS}<strong>${escapeHtml(t("setup_players_4_short"))}</strong></span>
            </span>
            <small>${escapeHtml(t("setup_players_4_sub"))}</small>
            ${showLiveCounts ? renderPublicQueueBadge(4) : ""}
          </span>
        </label>
      </div>
    </fieldset>
  `;
}

function renderVariantSelector(): string {
  const option = (variant: GameVariant): string => {
    const suit = variant === "paulista" ? "♠" : "♦";
    return `
      <label class="format-option variant-option">
        <input type="radio" name="variant" value="${variant}"${state.variant === variant ? " checked" : ""}>
        <span class="variant-button">
          <span class="radio-dot" aria-hidden="true"><span></span></span>
          <span class="variant-copy">
            <strong>${escapeHtml(t(`variant_${variant}_name`))}</strong>
            <small>${escapeHtml(t(`variant_${variant}_note`))}</small>
          </span>
          <span class="variant-suit" aria-hidden="true">${suit}</span>
        </span>
      </label>`;
  };
  return `
      <div class="variant-setup">
        <div class="variant-heading">
          <span class="section-number" aria-hidden="true">02</span>
          <div class="setup-copy">
            <h2>${escapeHtml(t("variant_label"))}</h2>
            <p>${escapeHtml(t("variant_hint"))}</p>
          </div>
        </div>
        <div class="variant-options" role="radiogroup" aria-label="${escapeHtml(t("variant_label"))}">
          ${option("paulista")}
          ${option("mineiro")}
        </div>
      </div>`;
}

function renderInviteGate(): string {
  const busy = state.busyForm !== "";
  const meta = state.inviteMeta;
  const askRole = shouldAskInviteRole(meta);
  const isPartner = state.inviteRole !== "opponent";
  const hasSavedName = state.playerName.trim() !== "";
  const heading = meta.hostName
    ? t("invite_gate_title_host", meta.hostName)
    : t("invite_gate_title_generic");
  const subtitle = askRole ? t("invite_gate_subtitle_teams") : t("invite_gate_subtitle_1v1");
  const badges: string[] = [];
  if (meta.variant) {
    badges.push(t(`variant_${meta.variant}_name`));
  }
  if (meta.numPlayers === 2) {
    badges.push(`${t("setup_players_2_short")} (${t("setup_players_2_sub")})`);
  } else if (meta.numPlayers === 4) {
    badges.push(`${t("setup_players_4_short")} (${t("setup_players_4_sub")})`);
  }

  return `
    <section class="invite-gate-shell" aria-label="${escapeHtml(t("invite_gate_title"))}">
      <div class="invite-gate-topbar">
        <div class="site-brand-group">
          ${renderSiteBrand("#")}
          ${renderNetModePill("light")}
        </div>
        ${renderLocaleForm(state.locale, busy, "invite-locale-select")}
      </div>

      <article class="surface-card invite-gate-card">
        <div class="invite-gate-hero">
          <div class="invite-mini-cards" aria-hidden="true">
            <span class="mini-card mini-card-back">4♣</span>
            <span class="mini-card mini-card-front">7♥</span>
          </div>
          <div class="invite-gate-copy">
            <span class="eyebrow"><span class="eyebrow-dot" aria-hidden="true"></span>${escapeHtml(t("invite_gate_eyebrow"))}</span>
            <h1>${escapeHtml(heading)}</h1>
            <p class="supporting-copy">${escapeHtml(subtitle)}</p>
            ${badges.length > 0 ? `<div class="invite-meta-pills">${badges.map((b) => `<span class="meta-pill">${escapeHtml(b)}</span>`).join("")}</div>` : ""}
          </div>
        </div>

        <form class="invite-gate-form" data-api-action="joinOnline" data-form-id="inviteGateJoin">
          <input type="hidden" name="key" value="${escapeHtml(state.pendingInvite)}">
          ${!askRole ? `<input type="hidden" name="role" value="opponent">` : ""}

          <div class="invite-step-block">
            <div class="invite-step-head">
              <span class="section-number" aria-hidden="true">01</span>
              <div class="setup-copy">
                <label for="invite-player-name">${escapeHtml(t("invite_gate_name_label"))}</label>
                <p id="invite-name-hint">${escapeHtml(hasSavedName ? t("invite_gate_saved_name_hint") : t("setup_profile_hint"))}</p>
              </div>
            </div>
            <input
              id="invite-player-name"
              class="identity-input invite-name-input"
              name="name"
              type="text"
              value="${escapeHtml(hasSavedName ? state.playerName : t("invite_guest_default_name"))}"
              placeholder="${escapeHtml(t("setup_name_placeholder"))}"
              autocomplete="nickname"
              maxlength="24"
              pattern=".*\\S.*"
              required
              aria-describedby="invite-name-hint"
              data-sync-player-name="true"
            >
          </div>

          ${askRole ? `
            <fieldset class="format-fieldset invite-role-fieldset invite-step-block">
              <legend class="sr-only">${escapeHtml(t("invite_gate_role_label"))}</legend>
              <div class="invite-step-head">
                <span class="section-number" aria-hidden="true">02</span>
                <div class="setup-copy">
                  <h2>${escapeHtml(t("invite_gate_role_label"))}</h2>
                  <p>${escapeHtml(t("invite_gate_role_hint"))}</p>
                </div>
              </div>
              <div class="format-toggle-grid invite-role-grid">
                <label class="format-option invite-role-option">
                  <input type="radio" name="role" value="partner" data-invite-role="true"${isPartner ? " checked" : ""}>
                  <span class="variant-button invite-role-card invite-role-card-ally">
                    <span class="radio-dot" aria-hidden="true"><span></span></span>
                    <span class="variant-copy">
                      <strong>${ICON_SHIELD} ${escapeHtml(t("invite_gate_role_partner_title"))}</strong>
                      <small>${escapeHtml(t("invite_gate_role_partner_sub"))}</small>
                    </span>
                  </span>
                </label>
                <label class="format-option invite-role-option">
                  <input type="radio" name="role" value="opponent" data-invite-role="true"${!isPartner ? " checked" : ""}>
                  <span class="variant-button invite-role-card invite-role-card-foe">
                    <span class="radio-dot" aria-hidden="true"><span></span></span>
                    <span class="variant-copy">
                      <strong>${ICON_SWORDS} ${escapeHtml(t("invite_gate_role_opponent_title"))}</strong>
                      <small>${escapeHtml(t("invite_gate_role_opponent_sub"))}</small>
                    </span>
                  </span>
                </label>
              </div>
            </fieldset>
          ` : ""}

          <div class="invite-gate-actions">
            <button class="play-button primary-button invite-submit-cta" type="submit"${busyAttr("inviteGateJoin")}>
              <span>${buttonLabel("inviteGateJoin", t("invite_gate_submit_short"))}</span>
              ${ICON_ARROW_RIGHT}
            </button>
            <button type="button" class="invite-gate-home-link" data-dismiss-invite="true">
              ${escapeHtml(t("invite_gate_back_home"))}
            </button>
          </div>
        </form>
      </article>
    </section>
  `;
}

function renderSetup(): string {
  const formName = state.playerName.trim();
  const isJoinTab = state.onlineTab === "join";
  const isPublicTab = state.onlineTab === "public";
  const isHostTab = !isJoinTab && !isPublicTab;
  const currentVariantQueueTotal = variantTotalQueueCount(state.queueCounts, state.variant);
  const otherVariant: GameVariant = state.variant === "paulista" ? "mineiro" : "paulista";
  const otherVariantQueueTotal = variantTotalQueueCount(state.queueCounts, otherVariant);
  const publicTotalLabel = currentVariantQueueTotal === 0
    ? t("queue_live_empty")
    : currentVariantQueueTotal === 1
      ? t("queue_live_one")
      : t("queue_live_many", currentVariantQueueTotal);

  return `
    <section class="setup-shell">
      <section class="hero" aria-label="Truco">
        <div class="hero-copy">
          <div class="eyebrow"><span class="eyebrow-dot" aria-hidden="true"></span> ${escapeHtml(t("hero_eyebrow"))}</div>
          <h1>${escapeHtml(t("hero_title_line1"))}<br>${escapeHtml(t("hero_title_line2_prefix"))}<em>${escapeHtml(t("hero_title_line2_em"))}</em></h1>
          <p class="hero-lead">${escapeHtml(t("hero_copy"))}</p>
          <a class="hero-cta" href="#jogar">
            <span>${escapeHtml(t("hero_cta"))}</span>
            ${ICON_ARROW_RIGHT}
          </a>
          <div class="hero-perks">
            <span>${ICON_CHECK} ${escapeHtml(t("hero_perk_free"))}</span>
            <span>${ICON_CHECK} ${escapeHtml(t("hero_perk_no_signup"))}</span>
            <span>${ICON_CHECK} ${escapeHtml(t("hero_perk_browser"))}</span>
          </div>
        </div>
        <div class="hero-art" role="img" aria-label="${escapeHtml(t("hero_art_aria"))}">
          <div class="table-oval" aria-hidden="true">
            <div class="table-stitch"></div>
            <span class="table-label">${escapeHtml(t("hero_art_label"))}</span>
          </div>
          <div class="card-fan" aria-hidden="true">
            ${renderPlayingCardArt("A", "♠", "fan-left")}
            ${renderPlayingCardArt("7", "♥", "fan-middle")}
            ${renderPlayingCardArt("4", "♣", "fan-right")}
          </div>
          <div class="truco-stamp" aria-hidden="true">TRUCO! ${ICON_SPARKLES}</div>
          <span class="art-spark spark-one" aria-hidden="true">✦</span>
          <span class="art-spark spark-two" aria-hidden="true">✧</span>
          <div class="art-caption" aria-hidden="true"><span class="caption-line"></span> ${escapeHtml(t("hero_art_caption"))}</div>
        </div>
      </section>

      <section class="game-setup" id="jogar" aria-label="${escapeHtml(t("setup_title"))}">
        <div class="player-setup">
          <span class="section-number" aria-hidden="true">01</span>
          <div class="setup-copy">
            <label for="player-name-shared">${escapeHtml(t("setup_profile_label"))}</label>
            <p id="player-name-hint">${escapeHtml(t("setup_profile_hint"))}</p>
          </div>
          <input
            id="player-name-shared"
            class="identity-input"
            name="name"
            type="text"
            value="${escapeHtml(state.playerName)}"
            placeholder="${escapeHtml(t("setup_name_placeholder"))}"
            autocomplete="nickname"
            maxlength="24"
            aria-describedby="player-name-hint"
            data-sync-player-name="true"
          >
        </div>
        ${renderVariantSelector()}
      </section>

      <section class="play-section" aria-labelledby="play-title">
        <div class="section-heading">
          <div>
            <span class="eyebrow">${escapeHtml(t("setup_play_eyebrow"))}</span>
            <h2 id="play-title">${escapeHtml(t("setup_play_heading"))}</h2>
          </div>
          <span class="selected-label"><span class="eyebrow-dot" aria-hidden="true"></span> ${escapeHtml(t(`variant_${state.variant}_name`))}</span>
        </div>

        <div class="play-grid">
          <article class="play-panel solo-panel">
            <div class="panel-top">
              <span class="mode-icon">${ICON_GAMEPAD}</span>
              <span class="pill">${ICON_ZAP} ${escapeHtml(t("setup_solo_pill"))}</span>
            </div>
            <h3>${escapeHtml(t("setup_solo_heading"))}</h3>
            <p class="panel-copy">${escapeHtml(t("setup_solo_body"))}</p>
            <form class="panel-bottom setup-main-form" data-api-action="startGame" data-form-id="startGame">
              <input type="hidden" name="name" value="${escapeHtml(formName)}" data-sync-player-name="true">
              <input type="hidden" name="variant" value="${state.variant}">
              <input type="hidden" name="cpuProfile" value="${state.cpuProfile}">
              ${renderPlayerCountToggle("offline", state.offlinePlayers, t("setup_solo_format_label"))}
              <div class="cpu-profile-selector" role="radiogroup" aria-label="${escapeHtml(state.locale === "en-US" ? "CPU style" : "Estilo da CPU")}">
                <span class="cpu-profile-label">${escapeHtml(state.locale === "en-US" ? "CPU style" : "Estilo da CPU")}</span>
                <div class="cpu-profile-pills">
                  ${(["prudente", "equilibrado", "malandro", "mestre"] as CPUProfile[]).map((prof) => {
                    const labels: Record<CPUProfile, [string, string]> = {
                      prudente: ["Prudente", "Cautious"],
                      equilibrado: ["Equilibrado", "Balanced"],
                      malandro: ["Malandro", "Bluffer"],
                      mestre: ["Mestre", "Master"],
                    };
                    const active = state.cpuProfile === prof;
                    return `<button type="button" role="radio" aria-checked="${active ? "true" : "false"}" class="cpu-pill${active ? " is-active" : ""}" data-cpu-profile="${prof}">${escapeHtml(state.locale === "en-US" ? labels[prof][1] : labels[prof][0])}</button>`;
                  }).join("")}
                </div>
              </div>
              <button class="play-button primary-button" type="submit"${busyAttr("startGame")}>
                <span>${buttonLabel("startGame", t("setup_solo_cta"))}</span>
                ${ICON_ARROW_RIGHT}
              </button>
              <span class="button-note">${ICON_SHIELD} ${escapeHtml(t("setup_solo_note"))}</span>
            </form>
          </article>

          <article class="play-panel friends-panel">
            <div class="panel-top">
              <span class="mode-icon">${ICON_USERS}</span>
              <span class="pill">${escapeHtml(t("setup_friends_pill"))}</span>
            </div>
            <h3>${escapeHtml(t("setup_friends_heading"))}</h3>
            <p class="panel-copy">${escapeHtml(t("setup_friends_body"))}</p>

            <div class="friends-tabs" role="tablist" aria-label="${escapeHtml(t("setup_online_title"))}">
              <button type="button" id="online-tab-host" role="tab" aria-selected="${isHostTab ? "true" : "false"}" aria-controls="online-tabpanel" tabindex="${isHostTab ? "0" : "-1"}" class="friends-tab-btn${isHostTab ? " active is-active" : ""}" data-online-tab="host">
                ${escapeHtml(t("setup_host_tab"))}
              </button>
              <button type="button" id="online-tab-public" role="tab" aria-selected="${isPublicTab ? "true" : "false"}" aria-controls="online-tabpanel" tabindex="${isPublicTab ? "0" : "-1"}" class="friends-tab-btn${isPublicTab ? " active is-active" : ""}" data-online-tab="public">
                <span>${escapeHtml(t("setup_public_tab"))}</span>${currentVariantQueueTotal > 0 ? `<span class="tab-live-count" aria-label="${escapeHtml(publicTotalLabel)}">${currentVariantQueueTotal}</span>` : ""}
              </button>
              <button type="button" id="online-tab-join" role="tab" aria-selected="${isJoinTab ? "true" : "false"}" aria-controls="online-tabpanel" tabindex="${isJoinTab ? "0" : "-1"}" class="friends-tab-btn${isJoinTab ? " active is-active" : ""}" data-online-tab="join">
                ${escapeHtml(t("setup_join_tab"))}
              </button>
            </div>

            <div id="online-tabpanel" class="friends-tabpanel" role="tabpanel" aria-labelledby="online-tab-${isHostTab ? "host" : isPublicTab ? "public" : "join"}">
            ${isHostTab ? `
              <p class="tab-description">${escapeHtml(t("setup_host_desc"))}</p>
              <form class="panel-bottom mode-form-clean" data-api-action="startOnlineHost" data-form-id="startOnlineHost">
                <input type="hidden" name="name" value="${escapeHtml(formName || t("name_placeholder"))}" data-sync-player-name="true">
                <input type="hidden" name="variant" value="${state.variant}">
                ${renderPlayerCountToggle("online", state.onlinePlayers, t("setup_players"))}
                <button class="play-button secondary-cta-button" type="submit"${busyAttr("startOnlineHost")}>
                  <span>${buttonLabel("startOnlineHost", t("setup_host_cta"))}</span>
                  ${ICON_ARROW_RIGHT}
                </button>
                <span class="button-note">${ICON_USERS} ${escapeHtml(t("setup_friends_note"))}</span>
                <details class="details-advanced" data-details-key="advanced-relay">
                  <summary>${escapeHtml(t("setup_advanced_short"))}</summary>
                  <div class="advanced-fields">
                    <label>
                      <span>${escapeHtml(t("setup_relay"))}</span>
                      <input name="relay_url" type="text" value="${escapeHtml(state.relayURL)}" placeholder="${escapeHtml(defaultRelayUrlForHost())}" autocomplete="off" title="${escapeHtml(t("setup_relay_hint"))}">
                    </label>
                    <label>
                      <span>${escapeHtml(t("setup_transport"))}</span>
                      <select name="transport_mode">
                        <option value="">${escapeHtml(t("transport_auto"))}</option>
                        <option value="tcp_tls">${escapeHtml(t("transport_direct"))}</option>
                        <option value="tailnet_tsnet_v1">${escapeHtml(t("transport_tailnet"))}</option>
                        <option value="relay_quic_v2">${escapeHtml(t("transport_relay"))}</option>
                      </select>
                    </label>
                  </div>
                </details>
              </form>
            ` : isPublicTab ? `
              <p class="tab-description">${escapeHtml(t("setup_public_desc"))}</p>
              ${state.queueCounts ? `
              <div class="public-live-bar" role="status" aria-live="polite">
                <span class="public-live-title"><i class="live-dot${currentVariantQueueTotal > 0 ? " is-pulsing" : ""}" aria-hidden="true"></i>${escapeHtml(t("queue_live_label", t(`variant_${state.variant}_name`)))}</span>
                <strong class="public-live-total">${escapeHtml(publicTotalLabel)}</strong>
              </div>` : ""}
              <form class="panel-bottom mode-form-clean" data-api-action="joinPublicQueue" data-form-id="joinPublicQueue">
                <input type="hidden" name="name" value="${escapeHtml(formName || t("name_placeholder"))}" data-sync-player-name="true">
                <input type="hidden" name="variant" value="${state.variant}">
                ${renderPlayerCountToggle("public", state.publicPlayers, t("setup_players"))}
                ${otherVariantQueueTotal > 0 ? `
                <div class="public-other-variant-hint">
                  <span>${escapeHtml(otherVariantQueueTotal === 1
                    ? t("queue_live_other_variant_one", t(`variant_${otherVariant}_name`))
                    : t("queue_live_other_variant_many", t(`variant_${otherVariant}_name`), otherVariantQueueTotal))}</span>
                  <button type="button" class="switch-variant-inline-btn" data-switch-variant="${otherVariant}">${escapeHtml(t("queue_live_switch_variant", t(`variant_${otherVariant}_short`)))}</button>
                </div>` : ""}
                <button class="play-button secondary-cta-button" type="submit"${busyAttr("joinPublicQueue")}>
                  <span>${buttonLabel("joinPublicQueue", t("setup_public_cta"))}</span>
                  ${ICON_ARROW_RIGHT}
                </button>
                <span class="button-note">${ICON_USERS} ${escapeHtml(t("setup_friends_note"))}</span>
              </form>
            ` : `
              <p class="tab-description">${escapeHtml(t("setup_join_desc"))}</p>
              <form class="panel-bottom mode-form-clean" data-api-action="joinOnline" data-form-id="joinOnline">
                <input type="hidden" name="name" value="${escapeHtml(formName || t("name_placeholder"))}" data-sync-player-name="true">
                <div class="join-fields">
                  <label>
                    <span>${escapeHtml(t("setup_invite"))}</span>
                    <input name="key" type="text" value="${escapeHtml(state.pendingInvite)}" autocomplete="off" placeholder="${escapeHtml(t("setup_invite_placeholder"))}" required>
                  </label>
                  <label>
                    <span>${escapeHtml(t("setup_role"))}</span>
                    <select name="role">
                      <option value="auto">${escapeHtml(t("role_auto"))}</option>
                      <option value="partner">${escapeHtml(t("role_partner"))}</option>
                      <option value="opponent">${escapeHtml(t("role_opponent"))}</option>
                    </select>
                  </label>
                </div>
                <button class="play-button secondary-cta-button" type="submit"${busyAttr("joinOnline")}>
                  <span>${buttonLabel("joinOnline", t("setup_join_cta"))}</span>
                  ${ICON_ARROW_RIGHT}
                </button>
                <span class="button-note">${ICON_USERS} ${escapeHtml(t("setup_friends_note"))}</span>
              </form>
            `}
            </div>
          </article>
        </div>
      </section>

      <section class="learn-strip">
        <span class="learn-icon">${ICON_BOOK}</span>
        <div class="learn-copy">
          <h3>${escapeHtml(t("setup_learn_title"))}</h3>
          <p>${escapeHtml(t("setup_learn_body"))}</p>
        </div>
        <button type="button" class="learn-strip-btn" data-open-tutorial="true">
          <span>${escapeHtml(t("setup_learn_cta"))}</span>
          ${ICON_ARROW_UP_RIGHT}
        </button>
      </section>

      <section class="agent-strip">
        <span class="agent-icon">${ICON_BOT}</span>
        <div class="agent-copy">
          <h3>${escapeHtml(t("setup_agent_strip_title"))}</h3>
          <p>${escapeHtml(t("setup_agent_strip_body"))}</p>
        </div>
        <button type="button" class="agent-strip-btn" data-toggle-agent-setup="true" aria-expanded="${state.agentSetupOpen ? "true" : "false"}" aria-controls="agent-setup-card">
          <span>${escapeHtml(t(state.agentSetupOpen ? "setup_agent_strip_close" : "setup_agent_strip_open"))}</span>
          ${ICON_ARROW_RIGHT}
        </button>
      </section>

      ${state.agentSetupOpen ? renderAgentSetupCard(formName || t("name_placeholder")) : ""}
    </section>
  `;
}

const WHATSAPP_ICON_SVG = `<svg class="wa-icon" viewBox="0 0 24 24" width="20" height="20" aria-hidden="true" fill="currentColor"><path d="M20.52 3.48A11.86 11.86 0 0 0 12.06 0C5.49 0 .14 5.35.14 11.92c0 2.1.55 4.15 1.6 5.96L0 24l6.3-1.65a11.87 11.87 0 0 0 5.76 1.47h.01c6.57 0 11.92-5.35 11.92-11.92 0-3.18-1.24-6.17-3.47-8.42ZM12.07 21.8h-.01a9.87 9.87 0 0 1-5.03-1.38l-.36-.21-3.74.98 1-3.64-.24-.37a9.86 9.86 0 0 1-1.52-5.26c0-5.46 4.44-9.9 9.91-9.9 2.65 0 5.13 1.03 7 2.9a9.84 9.84 0 0 1 2.9 7c0 5.46-4.45 9.88-9.91 9.88Zm5.43-7.41c-.3-.15-1.76-.87-2.03-.97-.27-.1-.47-.15-.67.15-.2.3-.77.97-.94 1.17-.17.2-.35.22-.65.07-.3-.15-1.26-.46-2.4-1.48-.89-.79-1.49-1.77-1.66-2.07-.17-.3-.02-.46.13-.61.13-.13.3-.35.45-.52.15-.17.2-.3.3-.5.1-.2.05-.37-.02-.52-.08-.15-.67-1.62-.92-2.22-.24-.58-.49-.5-.67-.51h-.57c-.2 0-.52.07-.8.37-.27.3-1.04 1.02-1.04 2.48s1.07 2.88 1.22 3.08c.15.2 2.1 3.2 5.08 4.49.71.31 1.26.49 1.7.63.71.23 1.36.2 1.87.12.57-.09 1.76-.72 2.01-1.41.25-.7.25-1.29.17-1.42-.07-.12-.27-.2-.57-.35Z"/></svg>`;

function currentHostShareMeta(): Partial<InviteMeta> {
  const bundle = state.bundle;
  const lobby = bundle?.lobby;
  const slots = bundle?.ui?.lobby_slots || [];
  const hostSlot = slots.find((s) => s.is_host) || slots.find((s) => s.is_local);
  const hostName = (hostSlot?.name || state.playerName || "").trim();
  const numPlayersRaw = lobby?.num_players || slots.length;
  const numPlayers: 2 | 4 | 0 = numPlayersRaw === 4 ? 4 : numPlayersRaw === 2 ? 2 : 0;
  return {
    hostName,
    variant: bundleVariant(bundle),
    numPlayers,
  };
}

function buildInviteShareUrl(inviteKey: string): string {
  return buildInviteLinkUrl(window.location.href, inviteKey, currentHostShareMeta());
}

function buildWhatsAppShareUrl(inviteKey: string): string {
  const meta = currentHostShareMeta();
  const shareUrl = buildInviteLinkUrl(window.location.href, inviteKey, meta);
  const variantName = t(`variant_${meta.variant || bundleVariant(state.bundle)}_name`);
  const message = meta.hostName && meta.hostName !== t("name_placeholder")
    ? t("invite_whatsapp_msg_named", meta.hostName, variantName, shareUrl)
    : t("invite_whatsapp_msg", variantName, shareUrl);
  return `https://wa.me/?text=${encodeURIComponent(message)}`;
}

function renderInviteShareBox(inviteKey: string, bannerTitle = "", includeAgentPanel = false): string {
  const shareUrl = buildInviteShareUrl(inviteKey);
  const waUrl = buildWhatsAppShareUrl(inviteKey);
  return `
    <div class="invite-share-box">
      <div class="invite-share-copy">
        <h3>${escapeHtml(bannerTitle || t("lobby_share_title"))}</h3>
        <p>${escapeHtml(t("lobby_share_sub"))}</p>
      </div>
      <div class="invite-share-actions">
        <a class="whatsapp-button" href="${escapeHtml(waUrl)}" target="_blank" rel="noopener noreferrer">
          ${WHATSAPP_ICON_SVG}
          <span>${escapeHtml(t("invite_whatsapp"))}<span class="sr-only"> (${escapeHtml(t("a11y_opens_new_tab"))})</span></span>
        </a>
        <button type="button" class="copy-link-button" data-copy-text="${escapeHtml(shareUrl)}" data-copy-done="${escapeHtml(t("invite_link_copied"))}">
          ${ICON_LINK}
          <span>${escapeHtml(t("invite_copy_link"))}</span>
        </button>
      </div>
      <details class="lobby-more-details" data-details-key="lobby-more-${bannerTitle ? "rep" : "main"}"${includeAgentPanel && state.openAgentPanel ? " open" : ""}>
        <summary>${escapeHtml(t("lobby_more_options"))}</summary>
        <div class="lobby-more-body">
          <div class="manual-code-row">
            <code class="invite-code" data-copy-text="${escapeHtml(inviteKey)}" data-copy-done="${escapeHtml(t("copy_done"))}" role="button" tabindex="0" aria-label="${escapeHtml(t("a11y_copy_value", inviteKey))}" title="${escapeHtml(t("invite_click_copy"))}">${escapeHtml(inviteKey)}</code>
            <button type="button" class="ghost-button" data-copy-text="${escapeHtml(inviteKey)}" data-copy-done="${escapeHtml(t("copy_done"))}">
              ${escapeHtml(t("invite_copy"))}
            </button>
          </div>
          ${includeAgentPanel ? renderAgentInvitePanel(inviteKey) : ""}
        </div>
      </details>
    </div>
  `;
}

function latestReplacementInviteKey(): string {
  for (let i = state.events.length - 1; i >= 0; i--) {
    const ev = state.events[i];
    if (ev.kind === "replacement_invite" && typeof ev.payload?.invite_key === "string" && ev.payload.invite_key) {
      return ev.payload.invite_key;
    }
  }
  return "";
}

function renderQueue(): string {
  const queue = state.queue;
  if (!queue) {
    return renderSetup();
  }
  const defaultName = state.playerName || t("name_placeholder");
  const variantName = t(`variant_${queue.variant}_name`);
  const formatLabel = t(queue.numPlayers === 4 ? "queue_format_4" : "queue_format_2");
  const waiting = queue.phase === "waiting";

  const fallbackForms = (includeExtend: boolean): string => `
      <div class="queue-fallback-actions">
        ${includeExtend ? `
        <form data-api-action="joinPublicQueue" data-form-id="queueExtend">
          <input type="hidden" name="name" value="${escapeHtml(defaultName)}" data-sync-player-name="true">
          <input type="hidden" name="variant" value="${queue.variant}">
          <input type="hidden" name="numPlayers" value="${queue.numPlayers}">
          <input type="hidden" name="extend" value="true">
          <button class="play-button primary-button" type="submit"${busyAttr("queueExtend")}><span>${buttonLabel("queueExtend", t("queue_continue_waiting"))}</span>${ICON_ARROW_RIGHT}</button>
        </form>` : `
        <form data-api-action="joinPublicQueue" data-form-id="queueRejoin">
          <input type="hidden" name="name" value="${escapeHtml(defaultName)}" data-sync-player-name="true">
          <input type="hidden" name="variant" value="${queue.variant}">
          <input type="hidden" name="numPlayers" value="${queue.numPlayers}">
          <button class="play-button primary-button" type="submit"${busyAttr("queueRejoin")}><span>${buttonLabel("queueRejoin", t("queue_rejoin"))}</span>${ICON_ARROW_RIGHT}</button>
        </form>`}
        <form data-api-action="startGame" data-form-id="queueCpu">
          <input type="hidden" name="name" value="${escapeHtml(defaultName)}" data-sync-player-name="true">
          <input type="hidden" name="variant" value="${queue.variant}">
          <input type="hidden" name="numPlayers" value="${queue.numPlayers}">
          <button class="play-button secondary-cta-button" type="submit"${busyAttr("queueCpu")}><span>${buttonLabel("queueCpu", t("queue_play_cpu"))}</span>${ICON_ARROW_RIGHT}</button>
        </form>
        <form data-api-action="startOnlineHost" data-form-id="queueInvite">
          <input type="hidden" name="name" value="${escapeHtml(defaultName)}" data-sync-player-name="true">
          <input type="hidden" name="variant" value="${queue.variant}">
          <input type="hidden" name="numPlayers" value="${queue.numPlayers}">
          <button class="play-button outline-cta-button" type="submit"${busyAttr("queueInvite")}><span>${buttonLabel("queueInvite", t("queue_create_invite"))}</span>${ICON_ARROW_RIGHT}</button>
        </form>
      </div>`;

  const headline = waiting
    ? t("queue_waiting_title")
    : t(queue.phase === "failed" ? "queue_failed_title" : "queue_expired_title");
  const body = waiting
    ? t("queue_waiting_body", variantName, formatLabel)
    : t(queue.phase === "failed" ? "queue_failed_body" : "queue_expired_body");

  return `
    <section class="queue-layout">
      <article class="surface-card queue-card">
        <div class="card-head">
          <div>
            <p class="eyebrow"><span class="eyebrow-dot" aria-hidden="true"></span> ${escapeHtml(t("queue_title"))}</p>
            <h1>${escapeHtml(headline)}</h1>
            <p class="supporting-copy">${escapeHtml(body)}</p>
            <div class="invite-meta-pills">
              <span class="meta-pill">${escapeHtml(variantName)}</span>
              <span class="meta-pill">${escapeHtml(formatLabel)}</span>
            </div>
          </div>
          ${waiting ? `
          <div class="lobby-top-actions">
            <form data-api-action="leavePublicQueue" data-form-id="queueCancel">
              <button class="ghost-button danger" type="submit"${busyAttr("queueCancel")}>${buttonLabel("queueCancel", t("queue_cancel"))}</button>
            </form>
          </div>` : ""}
        </div>
        ${waiting ? `
        <section class="lobby-starting-banner" role="status" aria-live="polite">
          <span class="lobby-starting-spinner" aria-hidden="true"></span>
          <span><strong>${escapeHtml(t("queue_waiting_title"))}</strong>
          <small>${escapeHtml(t("queue_waiting_hint"))}</small>
          <small>${escapeHtml(t("queue_keep_tab_open"))}</small></span>
        </section>
        <div class="telemetry-strip queue-telemetry">
          ${renderMetric(t("queue_waited"), formatWaited(queue.waitedSeconds))}
          ${renderMetric(t("queue_in_queue"), t("queue_in_queue_value", queue.waitingCount))}
          ${renderMetric(t("queue_position"), queue.position > 0 ? t("queue_position_value", queue.position, queue.numPlayers) : "—")}
        </div>
        ${queue.timedOut ? `
        <section class="queue-fallback" role="status">
          <strong>${escapeHtml(t("queue_timeout_title"))}</strong>
          <p class="supporting-copy">${escapeHtml(t("queue_timeout_body"))}</p>
          ${fallbackForms(true)}
        </section>` : ""}` : `
        ${queue.error ? `<p class="supporting-copy">${escapeHtml(queue.error)}</p>` : ""}
        <section class="queue-fallback" role="status">
          ${fallbackForms(false)}
          <button type="button" class="ghost-button" data-queue-back="true">${escapeHtml(t("queue_back"))}</button>
        </section>`}
      </article>
    </section>
  `;
}

function renderLobby(): string {
  const bundle = requireBundle();
  const lobby = bundle.lobby;
  const slots = bundle.ui.lobby_slots || [];
  const invite = lobby?.invite_key || "";
  const isHost = bundle.connection.is_host;
  const replacementInvite = latestReplacementInviteKey();
  const variant = bundleVariant(bundle);
  const starting = currentView() === "starting";
  const localSlot = slots.find((slot) => slot.is_local);
  const totalSeats = lobby?.num_players || slots.length || 2;
  const filledSeats = slots.filter((s) => !s.is_empty).length;
  const missingSeats = Math.max(0, totalSeats - filledSeats);
  const tableFull = missingSeats === 0 && totalSeats > 0;
  const effectiveRole = !isHost && localSlot && lobby
    ? actualGuestRole(localSlot.seat, lobby.host_seat)
    : (bundle.lobby?.role || "");
  const conflictBanner = !isHost && !starting && state.inviteRoleNotice
    ? `<section class="invite-role-conflict-banner" role="status" aria-live="polite">
        <span><span aria-hidden="true">ℹ️ </span>${escapeHtml(t(state.inviteRoleNotice === "partner_taken" ? "invite_role_conflict_partner_taken" : "invite_role_conflict_opponent_taken"))}</span>
      </section>`
    : "";

  const step1Done = true;
  const step2Done = tableFull || starting;
  const step3Active = tableFull || starting;

  const progressBar = `
    <ol class="lobby-steps-bar" aria-label="${escapeHtml(t("lobby_title"))}">
      <li class="lobby-step is-done">
        <span class="step-badge" aria-hidden="true">${step1Done ? ICON_CHECK : "1"}</span>
        <span>${escapeHtml(t(isHost ? "lobby_step_created" : "lobby_step_joined"))}</span>
      </li>
      <li class="lobby-step${step2Done ? " is-done" : " is-active"}">
        <span class="step-badge" aria-hidden="true">${step2Done ? ICON_CHECK : "2"}</span>
        <span>${escapeHtml(t(isHost ? "lobby_step_invite" : "lobby_step_waiting"))}</span>
      </li>
      <li class="lobby-step${step3Active ? " is-active" : ""}">
        <span class="step-badge" aria-hidden="true">3</span>
        <span>${escapeHtml(t(isHost ? "lobby_step_start" : "lobby_step_auto_start"))}</span>
      </li>
    </ol>`;

  const readinessCopy = tableFull
    ? t("lobby_ready_title")
    : missingSeats === 1
      ? t("lobby_missing_one")
      : t("lobby_missing_many", missingSeats);

  return `
    <section class="lobby-layout">
      <article class="surface-card invite-card lobby-lead-card">
        <div class="card-head">
          <div>
            <p class="eyebrow"><span class="eyebrow-dot" aria-hidden="true"></span> ${escapeHtml(isHost ? t("slot_host") : t("connection_online"))}</p>
            <h1>${escapeHtml(t("lobby_title"))}</h1>
            <div class="invite-meta-pills">
              <span class="meta-pill">${escapeHtml(t(`variant_${variant}_name`))}</span>
              <span class="meta-pill">${escapeHtml(t(totalSeats === 4 ? "queue_format_4" : "queue_format_2"))}</span>
              ${effectiveRole ? `<span class="meta-pill">${escapeHtml(formatRoleLabel(effectiveRole))}</span>` : ""}
            </div>
            <p class="lobby-variant-note">${escapeHtml(t(`lobby_variant_note_${variant}`))}</p>
          </div>
          <div class="lobby-top-actions">
            <form data-api-action="closeSession" data-form-id="closeSession">
              <button class="ghost-button danger" type="submit"${busyAttr("closeSession")}>${buttonLabel("closeSession", t("lobby_leave"))}</button>
            </form>
          </div>
        </div>

        ${progressBar}
        ${conflictBanner}

        ${starting ? `
        <section class="lobby-starting-banner" role="status" aria-live="polite">
          <span class="lobby-starting-spinner" aria-hidden="true"></span>
          <span><strong>${escapeHtml(t(isHost ? "lobby_starting_host_title" : "lobby_starting_title"))}</strong>
          <small>${escapeHtml(t(isHost ? "lobby_starting_host_body" : "lobby_starting_body"))}</small></span>
        </section>` : ""}

        ${!isHost && !starting ? `
        <section class="lobby-guest-relax" role="status" aria-live="polite">
          <span class="lobby-relax-icon" aria-hidden="true">${ICON_CHECK}</span>
          <div>
            <strong>${escapeHtml(t("lobby_guest_relax_title"))}</strong>
            <p>${escapeHtml(t("lobby_guest_relax_body"))}</p>
          </div>
        </section>` : ""}

        ${invite && !starting ? renderInviteShareBox(invite, "", isHost) : ""}
        ${replacementInvite && replacementInvite !== invite ? renderInviteShareBox(replacementInvite, t("invite_replacement_banner"), false) : ""}

        ${isHost && !starting ? `
        <div class="lobby-start-bar${tableFull ? " is-ready" : ""}">
          <div class="lobby-readiness">
            <strong>${escapeHtml(readinessCopy)}</strong>
            <span>${escapeHtml(t("lobby_seats_count", filledSeats, totalSeats))}</span>
          </div>
          <div class="lobby-start-actions">
            <form data-api-action="startOnlineMatch" data-form-id="startOnlineMatch">
              <input type="hidden" name="cpuProfile" value="${state.cpuProfile}">
              <button class="play-button primary-button lobby-start-cta" type="submit"${busyAttr("startOnlineMatch")}>
                <span>${buttonLabel("startOnlineMatch", t("lobby_start"))}</span>
                ${ICON_ARROW_RIGHT}
              </button>
            </form>
            ${!tableFull ? `
            <form data-api-action="startOnlineMatch" data-form-id="startOnlineMatchCPU">
              <input type="hidden" name="fillWithCPU" value="true">
              <input type="hidden" name="cpuProfile" value="${state.cpuProfile}">
              <button class="ghost-button lobby-fill-cpu-btn" type="submit"${busyAttr("startOnlineMatchCPU")}>
                ${buttonLabel("startOnlineMatchCPU", state.locale === "en-US" ? "Fill with CPU & start" : "Completar com CPU e iniciar")}
              </button>
            </form>` : ""}
          </div>
        </div>` : ""}
        ${state.spectatorCode ? `
        <div class="lobby-spectator-bar">
          <span>${escapeHtml(state.locale === "en-US" ? `Spectators: ${state.spectatorCount}` : `Espectadores: ${state.spectatorCount}`)}</span>
          <button type="button" class="ghost-button" data-copy-spectator-link="${escapeHtml(state.spectatorCode)}">
            ${escapeHtml(state.spectatorLinkCopied ? (state.locale === "en-US" ? "Link copied!" : "Link copiado!") : (state.locale === "en-US" ? "Copy watch link" : "Copiar link de espectador"))}
          </button>
        </div>` : ""}
      </article>

      <article class="surface-card seat-card">
        <div class="card-head">
          <h3>${escapeHtml(t("lobby_slots"))}</h3>
          <span class="meta-pill">${escapeHtml(t("lobby_seats_count", filledSeats, totalSeats))}</span>
        </div>
        <div class="seat-list">
          ${slots.map((slot) => renderSeat(slot, localSlot?.seat ?? -1)).join("")}
        </div>
      </article>

      <div class="lobby-side-stack">
        <article class="surface-card chat-card">
          <div class="card-head">
            <h3>${escapeHtml(t("lobby_chat"))}</h3>
            <form data-api-action="pollEvents" data-form-id="pollEvents">
              <button class="ghost-button" type="submit"${busyAttr("pollEvents")}>${buttonLabel("pollEvents", t("lobby_refresh"))}</button>
            </form>
          </div>
          <pre class="event-feed" role="log" aria-live="polite">${escapeHtml(renderEventFeed())}</pre>
          <form class="chat-form" data-api-action="sendChat" data-form-id="sendChat">
            <label class="sr-only" for="lobby-chat-input">${escapeHtml(t("a11y_chat_input_label"))}</label>
            <input id="lobby-chat-input" name="message" type="text" maxlength="256" autocomplete="off" placeholder="${escapeHtml(t("chat_placeholder"))}">
            <button class="secondary-button" type="submit"${busyAttr("sendChat")}>${buttonLabel("sendChat", t("lobby_chat_send"))}</button>
          </form>
          <button type="button" class="tutorial-rules-link" data-open-tutorial="true">${escapeHtml(t("setup_learn_cta"))} <span aria-hidden="true">↗</span></button>
        </article>
      </div>
    </section>
  `;
}

function renderSeat(slot: LobbySlotState, localSeat = -1): string {
  const sameTeamAsLocal = localSeat >= 0 ? (slot.seat % 2) === (localSeat % 2) : (slot.seat % 2) === 0;
  const teamLabel = localSeat >= 0
    ? (sameTeamAsLocal ? t("lobby_my_team") : t("lobby_other_team"))
    : (slot.seat % 2 === 0 ? t("lobby_team_1") : t("lobby_team_2"));
  const tags = [
    teamLabel,
    slot.is_local ? t("slot_you") : "",
    slot.is_host ? t("slot_host") : "",
    slot.is_permanent_cpu ? "CPU" : (slot.is_provisional_cpu ? t("slot_cpu") : ""),
    !slot.is_empty ? (slot.is_connected || slot.is_permanent_cpu ? t("slot_online") : t("slot_offline")) : "",
  ].filter(Boolean);
  const presence = slot.is_empty ? "empty" : (slot.is_permanent_cpu || slot.is_provisional_cpu) ? "cpu" : slot.is_connected ? "online" : "offline";

  return `
    <div class="seat-tile${slot.is_local ? " seat-tile-local" : ""}${slot.is_empty ? " seat-tile-empty" : ""}">
      <div class="seat-heading">
        <strong><i class="presence-dot presence-${presence}" aria-hidden="true"></i>${escapeHtml(slot.name || t("lobby_seat_open"))}</strong>
        <span class="seat-number">#${slot.seat + 1}</span>
      </div>
      <div class="tag-row">${tags.map((tag) => `<span>${escapeHtml(tag)}</span>`).join("")}</div>
      ${slot.can_vote_host || slot.can_request_replacement ? `
        <div class="seat-actions">
          ${slot.can_vote_host ? `<form data-api-action="sendHostVote" data-form-id="sendHostVote-${slot.seat}"><input type="hidden" name="slot" value="${slot.seat}"><button class="ghost-button" type="submit"${busyAttr(`sendHostVote-${slot.seat}`)}>${buttonLabel(`sendHostVote-${slot.seat}`, t("action_vote_host"))}</button></form>` : ""}
          ${slot.can_request_replacement ? `<form data-api-action="requestReplacementInvite" data-form-id="replacement-${slot.seat}"><input type="hidden" name="slot" value="${slot.seat}"><button class="ghost-button strong" type="submit"${busyAttr(`replacement-${slot.seat}`)}>${buttonLabel(`replacement-${slot.seat}`, t("action_replacement_invite"))}</button></form>` : ""}
        </div>
      ` : ""}
    </div>
  `;
}

function renderGame(): string {
  const bundle = requireBundle();
  const liveMatch = bundle.match;
  const match = activeDisplayMatch();
  if (!match || !liveMatch) {
    return renderSetup();
  }

  const now = Date.now();
  const trickHoldActive = state.uiFx.trickReveal !== null && state.uiFx.trickReveal.until > now;
  const localPlayer = match.Players.find((player) => player.ID === match.CurrentPlayerIdx) || match.Players[0];
  const localTeamId = localTeam(match);
  const opponentTeamId = localTeamId === 0 ? 1 : 0;
  const variant = matchVariant(match);
  const threshold = specialHandThreshold(variant);
  const pendingFor = trickHoldActive ? -1 : match.PendingRaiseFor;
  const pendingTo = match.PendingRaiseTo || nextStake(match.CurrentHand.Stake, variant);

  // During a trick resolution hold, pause interactive card/raise actions so the user sees the trick finish cleanly
  const canRespond = !trickHoldActive && bundle.ui.actions.can_accept;
  const canRaise = !trickHoldActive && bundle.ui.actions.can_ask_or_raise;
  const canPlay = !trickHoldActive && bundle.ui.actions.can_play_card;

  const topLine = trickHoldActive && state.uiFx.trickReveal
    ? formatTrickRevealHeadline(match, state.uiFx.trickReveal)
    : match.MatchFinished
      ? t("status_match_end")
      : match.CurrentHand.MaoDeOnzePending
        ? (match.CurrentHand.MaoDeOnzeTeam === localTeamId
            ? t("mao_special_banner_title", threshold, specialHandPlayStake(variant))
            : t("mao_special_waiting_title", threshold))
        : pendingFor === localTeamId
          ? t("status_pending_you", raiseLabel(pendingTo))
          : pendingFor >= 0
            ? t("status_pending_other", playerName(match, match.TurnPlayer), raiseLabel(pendingTo))
            : match.TurnPlayer === match.CurrentPlayerIdx
              ? t("status_your_turn")
              : t("status_wait_turn", playerName(match, match.TurnPlayer));

  const usScore = teamScore(match, localTeamId);
  const themScore = teamScore(match, opponentTeamId);
  const currentStake = match.CurrentHand.Stake;
  const stakeLabel = pendingFor >= 0
    ? `${t("game_pending_raise")} ${raiseLabel(pendingTo)} (${pendingTo})`
    : currentStake === 1
      ? t("game_hud_worth_1")
      : t("game_hud_worth_n", currentStake);

  const tableTitle = isOnlineMode() ? t("game_title_online") : t("game_title_offline");
  const waitingOnOthers = !match.MatchFinished && !canPlay && !canRespond;
  const handStatusClasses = [
    "hand-status",
    trickHoldActive ? "hand-status-reveal" : waitingOnOthers ? "hand-status-waiting" : "hand-status-action",
  ].filter(Boolean).join(" ");

  const enterBoardClass = state.lastRenderedView !== "game" ? " board-fade-in" : "";
  const manilhaRank = match.CurrentHand.Manilha || "-";
  const vira = match.CurrentHand.Vira;

  const usScoreAnim = state.uiFx.scoreAnim && state.uiFx.scoreAnim.until > now && state.uiFx.scoreAnim.side === "us" ? state.uiFx.scoreAnim : null;
  const themScoreAnim = state.uiFx.scoreAnim && state.uiFx.scoreAnim.until > now && state.uiFx.scoreAnim.side === "them" ? state.uiFx.scoreAnim : null;
  const stakeAnim = state.uiFx.stakeAnim && state.uiFx.stakeAnim.until > now ? state.uiFx.stakeAnim : null;
  const turnHandoffActive = state.uiFx.turnHandoffUntil > now && (canPlay || canRespond);

  return `
    <section class="game-layout">
      <h1 class="sr-only">${escapeHtml(tableTitle)} — ${escapeHtml(t(`variant_${variant}_name`))}</h1>
      <header class="game-topbar surface-card score-card">
        <div class="topbar-left">
          <div class="topbar-brand">
            <span class="topbar-mode-pill">${escapeHtml(tableTitle)} · ${escapeHtml(t(`variant_${variant}_short`))}</span>
            ${renderNetModePill("game")}
            ${state.agentMode ? `<span class="topbar-agent-pill"><span aria-hidden="true">🤖 </span>${escapeHtml(t("agent_mode_badge"))}</span>` : ""}
            ${isMineiro(variant) ? `
              <div class="topbar-trump-pill" title="${escapeHtml(t("game_no_vira"))}">
                <span class="trump-highlight"><span aria-hidden="true">★ </span>${escapeHtml(t("game_fixed_manilhas"))}: <strong>${escapeHtml(t("game_fixed_manilhas_detail"))}</strong></span>
              </div>
            ` : vira && vira.Rank ? `
              <div class="topbar-trump-pill" title="${escapeHtml(t("game_manilha_hint"))}: ${escapeHtml(t("game_manilha_detail"))}">
                <span>${escapeHtml(t("game_vira"))}: <strong aria-hidden="true">${escapeHtml(vira.Rank)}${escapeHtml(suitSymbol(vira.Suit))}</strong><span class="sr-only">${escapeHtml(cardLabel(vira))}</span></span>
                <span class="trump-divider" aria-hidden="true">·</span>
                <span class="trump-highlight"><span aria-hidden="true">★ </span>${escapeHtml(t("game_manilha"))}: <strong>${escapeHtml(manilhaRank)}</strong></span>
              </div>
            ` : ""}
          </div>
        </div>

        <div class="topbar-scoreboard">
          <div class="score-block score-block-friendly${usScore >= threshold ? " score-block-matchpoint" : ""}${usScoreAnim ? " score-block-scored" : ""}" data-team="us">
            <div class="score-block-head">
              <span>${escapeHtml(t("team_us"))}</span>
              <span class="score-value-group">
                ${usScoreAnim ? `<em class="score-delta-pop">+${usScoreAnim.delta}</em>` : ""}
                <strong data-score="${usScore}">${usScore}</strong><small class="score-goal">/12</small>
              </span>
            </div>
            ${renderMatchRoadTo12(t("team_us"), usScore, "us", usScoreAnim, threshold)}
          </div>
          <div class="score-center">
            <span class="score-round-tag">${escapeHtml(t("game_round"))} ${Math.min(match.CurrentHand.Round, 3)}/3 · ${escapeHtml(t("game_target"))}</span>
            <strong class="score-stake-badge${pendingFor >= 0 ? " score-stake-pending" : ""}${stakeAnim?.kind === "raise" ? " score-stake-raised" : ""}${stakeAnim?.kind === "accepted" ? " score-stake-accepted" : ""}">${escapeHtml(stakeLabel)}</strong>
            <div class="trick-dots" aria-label="${escapeHtml(t("game_trick_track"))}">${renderTrickDots(match)}</div>
          </div>
          <div class="score-block score-block-foe${themScore >= threshold ? " score-block-matchpoint" : ""}${themScoreAnim ? " score-block-scored" : ""}" data-team="them">
            <div class="score-block-head">
              <span>${escapeHtml(t("team_them"))}</span>
              <span class="score-value-group">
                ${themScoreAnim ? `<em class="score-delta-pop">+${themScoreAnim.delta}</em>` : ""}
                <strong data-score="${themScore}">${themScore}</strong><small class="score-goal">/12</small>
              </span>
            </div>
            ${renderMatchRoadTo12(t("team_them"), themScore, "them", themScoreAnim, threshold)}
          </div>
        </div>

        <div class="topbar-right">
          ${renderSoundToggle("topbar-sound-btn")}
          <button type="button" class="ghost-button topbar-drawer-btn${state.drawerOpen ? " is-active" : ""}" data-toggle-drawer="true" aria-expanded="${state.drawerOpen ? "true" : "false"}" aria-controls="game-drawer">
            ${escapeHtml(t("game_drawer_toggle"))}${state.hasUnreadDrawer && !state.drawerOpen ? `<span class="drawer-unread-dot" aria-hidden="true"></span><span class="sr-only"> — ${escapeHtml(t("a11y_drawer_unread"))}</span>` : ""}
          </button>
          <form data-api-action="closeSession" data-form-id="closeSession">
            <button class="ghost-button danger topbar-leave-btn" type="submit"${busyAttr("closeSession")}>${buttonLabel("closeSession", isOnlineMode() ? t("lobby_leave") : t("game_leave"))}</button>
          </form>
        </div>
      </header>

      <div class="game-main-column">
        ${state.spectatorMode ? `
        <div class="spectator-banner" role="status" aria-live="polite">
          <span>👁️ ${escapeHtml(state.locale === "en-US" ? `Watching live (${state.spectatorCount})` : `Assistindo ao vivo (${state.spectatorCount})`)}</span>
          <form data-api-action="reset" data-form-id="leaveSpectator">
            <button type="submit" class="ghost-button">${escapeHtml(state.locale === "en-US" ? "Leave" : "Sair")}</button>
          </form>
        </div>` : ""}
        <article class="board-card">
          <div class="board-stage board-stage-${match.NumPlayers}${enterBoardClass}">
            ${renderPlayers(match, trickHoldActive)}
            ${renderLiveFeedTicker(match)}
            <div class="center-table">
              <div class="table-core">
                <div class="table-core-body">
                  ${renderCenterViraPedestal(match)}
                  <div class="center-arena-stage">
                    ${renderCenterTableArena(match)}
                  </div>
                </div>
              </div>
            </div>
            ${renderTrickPiles(match)}
          </div>
        </article>

        <article class="surface-card action-dock${canPlay || canRespond ? " action-dock-turn" : ""}${turnHandoffActive ? " turn-handoff-flash" : ""}">
          ${renderCallResponseBanner(match, localTeamId, canRespond, canRaise, bundle.ui.actions.can_accept, bundle.ui.actions.can_refuse, pendingFor, pendingTo)}
          <div class="action-dock-grid">
            <div class="hand-tray">
              <div class="hand-tray-header">
                <div class="hand-owner">
                  <strong>${escapeHtml(localPlayer?.Name || t("game_you"))}</strong>
                  <span class="team-chip team-chip-ally">${escapeHtml(t("team_us"))}</span>
                </div>
                <div class="${handStatusClasses}" role="status" aria-live="polite">
                  ${waitingOnOthers && !trickHoldActive ? `<i class="status-dot" aria-hidden="true"></i>` : ""}
                  <span>${escapeHtml(topLine)}</span>
                </div>
              </div>
              <div class="hand-row">
                ${state.spectatorMode
                  ? (localPlayer?.Hand || []).map(() => `<span class="card-back" aria-hidden="true"></span>`).join("")
                  : (localPlayer?.Hand || []).map((card, index, hand) => renderPlayableCard(match, card, index, hand.length, canPlay, bundle.ui.actions.can_play_face_down ?? (match.CurrentHand.Round >= 2 && !match.CurrentHand.IsMaoDeFerro), match.CurrentHand.Manilha)).join("")}
              </div>
            </div>
            ${!state.spectatorMode && !canRespond && (canRaise || match.MatchFinished || bundle.ui.actions.can_send_signal) ? `
              <div class="dock-controls">
                <div class="control-stack">
                  ${renderTurnControls(canRaise, match.MatchFinished && !trickHoldActive, currentStake, variant, usScore === threshold)}
                  ${!match.MatchFinished && bundle.ui.actions.can_send_signal ? `
                    <div class="signal-control-wrap">
                      <button type="button" class="ghost-button signal-trigger-btn" data-toggle-signals="true" aria-expanded="${state.signalPopoverOpen ? "true" : "false"}">
                        <span aria-hidden="true">😉</span> ${escapeHtml(state.locale === "en-US" ? "Signal" : "Sinal")}
                      </button>
                      ${renderSignalPopover(state.signalPopoverOpen, state.locale, false)}
                    </div>
                  ` : ""}
                </div>
              </div>
            ` : ""}
          </div>
        </article>
      </div>

      ${renderGameSideDrawer(bundle, match)}
      ${!trickHoldActive && liveMatch.MatchFinished ? renderOverlay(liveMatch, localTeamId) : ""}
    </section>
  `;
}

function renderCallResponseBanner(
  match: MatchSnapshot,
  localTeamId: number,
  canRespond: boolean,
  canRaise: boolean,
  canAccept: boolean,
  canRefuse: boolean,
  pendingFor: number,
  pendingTo: number,
): string {
  if (match.MatchFinished) {
    return "";
  }
  const variant = matchVariant(match);
  const threshold = specialHandThreshold(variant);
  if (match.CurrentHand.MaoDeOnzePending) {
    if (canRespond && match.CurrentHand.MaoDeOnzeTeam === localTeamId) {
      return `
        <div class="call-banner call-banner-urgent call-banner-mao11" role="alert">
          <div class="call-banner-copy">
            <strong><span aria-hidden="true">⚡ </span>${escapeHtml(t("mao_special_banner_title", threshold, specialHandPlayStake(variant)))}</strong>
            <span>${escapeHtml(t(`mao_special_banner_sub_${variant}`))}</span>
          </div>
          <div class="call-banner-actions">
            ${canAccept ? `<form data-api-action="accept" data-form-id="accept"><button class="secondary-button call-btn-accept" data-agent-action="accept" type="submit" aria-keyshortcuts="a"${busyAttr("accept")}><kbd class="keycap">A</kbd> ${buttonLabel("accept", t("mao_special_play_btn", threshold, specialHandPlayStake(variant)))}</button></form>` : ""}
            ${canRefuse ? `<form data-api-action="refuse" data-form-id="refuse"><button class="ghost-button danger call-btn-refuse" data-agent-action="refuse" type="submit" aria-keyshortcuts="r c"${busyAttr("refuse")}><kbd class="keycap">R</kbd> ${buttonLabel("refuse", t("mao_special_fold_btn", specialHandRefuseStake(variant)))}</button></form>` : ""}
          </div>
        </div>
      `;
    }
    return `
      <div class="call-banner call-banner-waiting call-banner-mao11" role="status">
        <div class="call-banner-copy">
          <strong><span aria-hidden="true">⏳ </span>${escapeHtml(t("mao_special_waiting_title", threshold))}</strong>
          <span>${escapeHtml(t("mao_special_waiting_sub"))}</span>
        </div>
      </div>
    `;
  }
  if (match.CurrentHand.IsMaoDeFerro && pendingFor < 0) {
    return `
      <div class="call-banner call-banner-waiting call-banner-mao-ferro" role="status">
        <div class="call-banner-copy">
          <strong><span aria-hidden="true">🔥 </span>${escapeHtml(t("mao_ferro_banner_title", threshold, threshold))}</strong>
          <span>${escapeHtml(t(`mao_ferro_banner_sub_${variant}`))}</span>
        </div>
      </div>
    `;
  }
  if (pendingFor < 0) {
    return "";
  }
  const requesterName = match.CurrentHand.RaiseRequester >= 0
    ? playerName(match, match.CurrentHand.RaiseRequester)
    : pendingFor === localTeamId
      ? t("game_opponent")
      : t("team_us");
  const callName = raiseLabel(pendingTo);
  const currentStake = match.CurrentHand.Stake;

  if (canRespond && pendingFor === localTeamId) {
    const nextLevel = nextStake(pendingTo, variant);
    const canEscalate = canRaise && nextLevel > pendingTo;
    return `
      <div class="call-banner call-banner-urgent call-banner-enter" role="alert">
        <div class="call-banner-copy">
          <strong><span aria-hidden="true">🔥 </span>${escapeHtml(t("game_call_banner_title", requesterName, callName.toUpperCase()))}</strong>
          <span>${escapeHtml(t("game_call_banner_sub", pendingTo, currentStake, currentStake > 1 ? "s" : ""))}</span>
        </div>
        <div class="call-banner-actions">
          ${canAccept ? `<form data-api-action="accept" data-form-id="accept"><button class="secondary-button call-btn-accept" data-agent-action="accept" type="submit" aria-keyshortcuts="a"${busyAttr("accept")}><kbd class="keycap">A</kbd> ${buttonLabel("accept", t("game_accept_btn", pendingTo))}</button></form>` : ""}
          ${canEscalate ? `<form data-api-action="truco" data-form-id="raise"><button class="primary-button call-btn-raise" data-agent-action="truco" type="submit" aria-keyshortcuts="t s"${busyAttr("raise")}><kbd class="keycap">T</kbd> ${buttonLabel("raise", t("game_ask_raise_btn", raiseLabel(nextLevel), nextLevel))}</button></form>` : ""}
          ${canRefuse ? `<form data-api-action="refuse" data-form-id="refuse"><button class="ghost-button danger call-btn-refuse" data-agent-action="refuse" type="submit" aria-keyshortcuts="r c"${busyAttr("refuse")}><kbd class="keycap">R</kbd> ${buttonLabel("refuse", t("game_refuse_btn", currentStake))}</button></form>` : ""}
        </div>
      </div>
    `;
  }

  const responderName = playerName(match, match.TurnPlayer);
  return `
    <div class="call-banner call-banner-waiting call-banner-enter" role="status">
      <div class="call-banner-copy">
        <strong><span aria-hidden="true">⏳ </span>${escapeHtml(t("game_call_waiting_title", callName.toUpperCase()))}</strong>
        <span>${escapeHtml(t("game_call_waiting_sub", responderName, pendingTo))}</span>
      </div>
    </div>
  `;
}

function renderLiveFeedTicker(match: MatchSnapshot): string {
  const recentLogs = match.Logs.slice(-3).map((line) => localizeLogLine(line));
  if (recentLogs.length === 0) {
    return "";
  }
  return `
    <aside class="table-live-ticker" aria-label="${escapeHtml(t("game_activity"))}">
      ${recentLogs.map((line, idx) => `<div class="ticker-line${idx === recentLogs.length - 1 ? " ticker-line-latest" : ""}">${escapeHtml(line)}</div>`).join("")}
    </aside>
  `;
}

function renderGameSideDrawer(bundle: SnapshotBundle, match: MatchSnapshot): string {
  if (!state.drawerOpen) {
    return "";
  }
  const manilhaRank = match.CurrentHand.Manilha || "-";
  const variant = matchVariant(match);
  const replacementInvite = isOnlineMode() ? latestReplacementInviteKey() : "";
  const localTeamId = localTeam(match);
  const hasCPUPartner = match.NumPlayers === 4 && match.Players.some((p) => p.ID !== match.CurrentPlayerIdx && p.Team === localTeamId && p.CPU);
  const quickReplies = (bundle.locale || state.locale).toLowerCase().startsWith("en")
    ? ["Got anything?", "I have manilha", "I'm strong", "I'm weak", "Play face-down", "Call truco"]
    : ["Tem algo?", "Tenho manilha", "Tô forte", "Tô fraco", "Joga virada", "Pede truco"];
  const drawerError = state.error
    ? `<div class="runtime-banner drawer-error-banner" role="alert" aria-live="assertive">
        <span>${escapeHtml(state.error)}</span>
        <button type="button" class="banner-dismiss" data-dismiss-error="true" aria-label="${escapeHtml(t("banner_close"))}">×</button>
      </div>`
    : "";
  const actionableSlots = isOnlineMode()
    ? (bundle.ui.lobby_slots || []).filter((slot) => slot.can_vote_host || slot.can_request_replacement)
    : [];
  const drawerSeats = actionableSlots.length > 0
    ? `<div class="drawer-seats-box">
        <h4>${escapeHtml(t("drawer_table_seats"))}</h4>
        <div class="drawer-seats-list">${actionableSlots.map((slot) => renderSeat(slot)).join("")}</div>
      </div>`
    : "";
  return `
    <aside class="game-drawer-backdrop" data-close-drawer-backdrop="true">
      <article id="game-drawer" class="surface-card game-drawer" role="dialog" aria-modal="true" aria-labelledby="game-drawer-title">
        <div class="card-head">
          <h2 id="game-drawer-title">${escapeHtml(t("game_activity"))}</h2>
          <button type="button" class="ghost-button" data-toggle-drawer="true" data-dialog-initial-focus="true" aria-label="${escapeHtml(t("banner_close"))}">×</button>
        </div>
        ${drawerError}
        ${replacementInvite ? renderInviteShareBox(replacementInvite, t("invite_replacement_banner")) : ""}
        ${drawerSeats}
        <div class="telemetry-grid table-note-grid">
          ${renderMetric(t("game_rules_variant"), t(`variant_${variant}_name`))}
          ${isMineiro(variant)
            ? renderMetric(t("game_fixed_manilhas"), t("game_fixed_manilhas_detail"))
            : `${renderMetric(t("game_vira"), cardLabel(match.CurrentHand.Vira))}${renderMetric(t("game_manilha"), `${manilhaRank} (${t("game_manilha_detail")})`)}`}
          ${renderMetric(t("game_player_to_move"), playerName(match, match.TurnPlayer))}
        </div>
        <p class="drawer-variant-note">${escapeHtml(t(`lobby_variant_note_${variant}`))}</p>
        <div class="activity-summary">${escapeHtml(lastTrickCopy(match))}</div>
        <pre class="event-feed compact" role="log" aria-live="polite">${escapeHtml(renderEventFeed(match.Logs.slice(-10)))}</pre>
        ${hasCPUPartner ? `
          <div class="partner-quick-replies">
            ${quickReplies.map((msg, i) => `
              <form data-api-action="sendChat" data-form-id="quickChat-${i}">
                <input type="hidden" name="message" value="${escapeHtml(msg)}">
                <button class="ghost-button partner-chip" type="submit"${busyAttr(`quickChat-${i}`)}>${escapeHtml(msg)}</button>
              </form>
            `).join("")}
          </div>
        ` : ""}
        ${(isOnlineMode() || hasCPUPartner) ? `
          <form class="chat-form" data-api-action="sendChat" data-form-id="sendChat">
            <label class="sr-only" for="game-chat-input">${escapeHtml(t("a11y_chat_input_label"))}</label>
            <input id="game-chat-input" name="message" type="text" maxlength="256" autocomplete="off" placeholder="${escapeHtml(t("chat_placeholder"))}">
            <button class="secondary-button" type="submit"${busyAttr("sendChat")}>${buttonLabel("sendChat", t("lobby_chat_send"))}</button>
          </form>
        ` : ""}
      </article>
    </aside>
  `;
}

function renderPlayers(match: MatchSnapshot, trickHoldActive: boolean): string {
  const positions = seatPositions(match);
  const localTeamId = localTeam(match);
  return match.Players
    .filter((player) => player.ID !== match.CurrentPlayerIdx)
    .map((player) => {
      const position = positions.get(player.ID) || "top";
      const isAlly = player.Team === localTeamId;
      const relation = isAlly ? t("game_partner") : t("game_opponent");
      const teamClass = isAlly ? "team-ally" : "team-foe";
      const teamBadge = isAlly ? "🛡" : "⚔";
      const isTurn = !trickHoldActive && !match.MatchFinished && player.ID === match.TurnPlayer;
      const sigBadge = state.activeSignalBadge && state.activeSignalBadge.seat === player.ID && state.activeSignalBadge.until > Date.now()
        ? state.activeSignalBadge
        : null;
      const timerRem = isTurn && state.turnTimer?.active && state.turnTimer.seat === player.ID
        ? Math.max(0, state.turnTimer.remainingSeconds - Math.floor((Date.now() - state.turnTimerReceivedAt) / 1000))
        : -1;

      const revealPartnerHand = !state.spectatorMode && isAlly &&
        match.NumPlayers === 4 &&
        match.CurrentHand.IsMaoDeOnze &&
        !match.CurrentHand.IsMaoDeFerro &&
        match.CurrentHand.MaoDeOnzeTeam === localTeamId;

      return `
        <div class="player-seat seat-${position} ${teamClass}${isTurn ? " seat-turn" : ""}">
          ${sigBadge ? `<div class="signal-badge${sigBadge.caught ? " is-caught" : ""}" role="status">${escapeHtml(sigBadge.text)}</div>` : ""}
          <div class="player-head">
            <div class="player-title-row">
              <strong><span class="team-badge team-badge-${isAlly ? "ally" : "foe"}" aria-hidden="true">${teamBadge}</span>${escapeHtml(player.Name)}</strong>
              ${isTurn ? `<span class="turn-indicator-pill">${escapeHtml(t("game_turn_badge"))}${timerRem >= 0 ? ` · ${timerRem}s` : ""}</span>` : ""}
            </div>
            <span class="team-label team-label-${isAlly ? "ally" : "foe"}">${escapeHtml(relation)}${player.CPU ? ` · ${escapeHtml(t("game_cpu"))}` : ""}</span>
          </div>
          <div class="player-cards" aria-label="${escapeHtml(t("game_cards_count", player.Hand.length))}">
            ${player.Hand.map((card) => (revealPartnerHand && card.Rank
              ? renderCard(card, "small", isManilhaCard(card, matchVariant(match), match.CurrentHand.Manilha))
              : `<span class="card-back tiny" aria-hidden="true"></span>`)).join("")}
          </div>
        </div>
      `;
    })
    .join("");
}

function renderCenterTableArena(match: MatchSnapshot): string {
  const now = Date.now();
  const reveal = state.uiFx.trickReveal;
  const positions = seatPositions(match);

  if (reveal && reveal.until > now && reveal.cards.length > 0) {
    const headline = formatTrickRevealHeadline(match, reveal);
    const cardsHtml = reveal.cards.map((played, index) => {
      const seatPos = positions.get(played.PlayerID) || "top";
      const isWinner = !reveal.tie && played.PlayerID === reveal.winner;
      const animKey = `reveal:${reveal.seq}:${index}:${played.PlayerID}`;
      const shouldEnter = index === reveal.cards.length - 1 && consumeCardAnimationKey(animKey);
      const classes = [
        "played-card",
        `played-from-${seatPos}`,
        "played-card-replay",
        isWinner ? "played-card-winner" : "",
        reveal.tie ? "played-card-tied" : "",
        shouldEnter ? "played-card-enter" : "",
      ].filter(Boolean).join(" ");

      const statusBadge = isWinner
        ? `<span class="played-card-status played-card-status-win"><span aria-hidden="true">★ </span>${escapeHtml(t("trick_winner_card_badge"))}</span>`
        : reveal.tie
          ? `<span class="played-card-status played-card-status-tie">${escapeHtml(t("trick_tied_card_badge"))}</span>`
          : "";

      return `
        <div class="${classes}">
          <span class="played-card-owner">${escapeHtml(playerName(match, played.PlayerID))}</span>
          ${played.FaceDown ? `<span class="card-back small" role="img" aria-label="${escapeHtml(t("game_covered_card"))}"></span>` : renderCard(played.Card, "small", isManilhaCard(played.Card, reveal.variant, reveal.manilha), false, reveal.variant)}
          ${statusBadge}
        </div>
      `;
    }).join("");

    return `
      <div class="arena-headline arena-headline-${reveal.tie ? "tie" : reveal.team === localTeam(match) ? "us" : "them"}">
        ${escapeHtml(headline)}
      </div>
      <div class="round-pile round-pile-spatial">${cardsHtml}</div>
    `;
  }

  const roundCards = match.CurrentHand.RoundCards || [];
  if (roundCards.length === 0) {
    const isMyTurn = match.TurnPlayer === match.CurrentPlayerIdx && match.PendingRaiseFor < 0;
    const waitText = isMyTurn
      ? t("game_table_waiting")
      : t("game_table_waiting_other", playerName(match, match.TurnPlayer));
    return `
      <div class="round-pile round-pile-empty">
        <div class="empty-felt-prompt">
          <span class="empty-felt-card-slot" aria-hidden="true"></span>
          <p>${escapeHtml(waitText)}</p>
        </div>
      </div>
    `;
  }

  const leadInfo = evaluateLeadingPlayedCard(roundCards, matchVariant(match), match.CurrentHand.Manilha, match.Players);

  const cardsHtml = roundCards.map((played, index) => {
    const seatPos = positions.get(played.PlayerID) || "top";
    const key = roundCardKey(match, played, index);
    const shouldAnimate = consumeCardAnimationKey(key);
    const isLeading = roundCards.length > 1 && !leadInfo.isTie && leadInfo.winnerIndex === index;
    const isTiedLead = roundCards.length > 1 && leadInfo.isTie && leadInfo.tiedIndices.has(index);

    const classes = [
      "played-card",
      `played-from-${seatPos}`,
      shouldAnimate ? "played-card-enter" : "",
      isLeading ? "played-card-leading" : "",
    ].filter(Boolean).join(" ");

    const faceDownClasses = [
      "card-back",
      "small",
      shouldAnimate && played.FaceDown ? "card-back-flip-in" : "",
    ].filter(Boolean).join(" ");

    const statusBadge = isLeading
      ? `<span class="played-card-status played-card-status-lead">${escapeHtml(t("trick_leading_card_badge"))}</span>`
      : isTiedLead
        ? `<span class="played-card-status played-card-status-tie">${escapeHtml(t("trick_tied_card_badge"))}</span>`
        : "";

    return `
      <div class="${classes}">
        <span class="played-card-owner">${escapeHtml(playerName(match, played.PlayerID))}</span>
        ${played.FaceDown ? `<span class="${faceDownClasses}" role="img" aria-label="${escapeHtml(t("game_covered_card"))}"></span>` : renderCard(played.Card, "small", isManilhaCard(played.Card, matchVariant(match), match.CurrentHand.Manilha), false, matchVariant(match))}
        ${statusBadge}
      </div>
    `;
  }).join("");

  return `<div class="round-pile round-pile-spatial">${cardsHtml}</div>`;
}

function evaluateLeadingPlayedCard(
  roundCards: PlayedCard[],
  variant: GameVariant,
  manilha: string,
  players: MatchSnapshot["Players"],
): { winnerIndex: number; isTie: boolean; tiedIndices: Set<number> } {
  let bestPower = -1;
  let winnerIndex = -1;
  let winnerTeam = -1;
  let isTie = false;
  const tiedIndices = new Set<number>();

  roundCards.forEach((played, idx) => {
    if (played.FaceDown || !played.Card.Rank) {
      return;
    }
    const power = cardPowerFor(played.Card, variant, manilha);
    const team = players.find((p) => p.ID === played.PlayerID)?.Team ?? -1;
    if (power > bestPower) {
      bestPower = power;
      winnerIndex = idx;
      winnerTeam = team;
      isTie = false;
      tiedIndices.clear();
      tiedIndices.add(idx);
    } else if (power === bestPower && bestPower > 0 && team !== winnerTeam) {
      isTie = true;
      tiedIndices.add(idx);
    }
  });

  return { winnerIndex, isTie, tiedIndices };
}

function formatTrickRevealHeadline(match: MatchSnapshot, reveal: TrickRevealState): string {
  if (reveal.tie) {
    return t("trick_tie", reveal.round);
  }
  return t("trick_win", playerName(match, reveal.winner), reveal.round);
}

const MATCH_TARGET_POINTS = 12;

function renderMatchRoadTo12(
  teamLabel: string,
  points: number,
  side: "us" | "them",
  anim: ScoreAnimState | null = null,
  threshold: number = MATCH_TARGET_POINTS - 1,
): string {
  const clamped = Math.max(0, Math.min(MATCH_TARGET_POINTS, points));
  const isMatchPoint = clamped >= threshold;
  const groups = Array.from({ length: 4 }, (_, groupIdx) => {
    const pips = Array.from({ length: 3 }, (_, offset) => {
      const idx = groupIdx * 3 + offset;
      const filled = idx < clamped;
      const isNew = anim !== null && filled && idx >= anim.from && idx < anim.to;
      const cls = [
        "score-bean",
        filled ? "score-bean-filled" : "score-bean-empty",
        filled && isMatchPoint ? "score-bean-gold" : "",
        isNew ? "score-bean-new" : "",
      ].filter(Boolean).join(" ");
      const delayMs = isNew ? Math.min((idx - anim.from) * 40, 240) : 0;
      const delayStyle = isNew ? ` style="--bean-delay:${delayMs}ms"` : "";
      return `<span class="${cls}"${delayStyle}></span>`;
    }).join("");
    return `<span class="score-bean-group">${pips}</span>`;
  }).join("");
  const ariaLabel = `${teamLabel}: ${clamped}/${MATCH_TARGET_POINTS}`;
  return `
    <div class="score-road score-road-${side}${isMatchPoint ? " score-road-matchpoint" : ""}">
      <div class="score-beans" aria-hidden="true">${groups}</div>
      <progress class="score-progress" max="${MATCH_TARGET_POINTS}" value="${clamped}" aria-label="${escapeHtml(ariaLabel)}"></progress>
    </div>
  `;
}

function renderTrickDots(match: MatchSnapshot): string {
  const localTeamId = localTeam(match);
  const prevResults = state.uiFx.prevTrickResults;
  const summaries: string[] = [];
  const dots = Array.from({ length: 3 }, (_, index) => {
    const result = match.CurrentHand.TrickResults[index];
    const isNewDot = result !== undefined && prevResults[index] === undefined;
    let label = t("game_trick_pending");
    let glyph = "○";
    let className = "trick-dot";
    if (result === -1) {
      label = t("game_trick_draw");
      glyph = "=";
      className += " trick-dot-draw";
    } else if (result === 0 || result === 1) {
      const isUs = result === localTeamId;
      label = isUs ? t("team_us") : t("team_them");
      glyph = isUs ? "✓" : "×";
      className += isUs ? " trick-dot-us" : " trick-dot-them";
    }
    if (isNewDot) {
      className += " trick-dot-new";
    }
    summaries.push(t("a11y_trick_summary", index + 1, label));
    return `<span class="${className}" title="${escapeHtml(t("game_trick_label", index + 1))} · ${escapeHtml(label)}" aria-hidden="true">${glyph}</span>`;
  }).join("");
  return `${dots}<span class="sr-only">${escapeHtml(summaries.join(", "))}</span>`;
}

function renderCenterViraPedestal(match: MatchSnapshot): string {
  if (isMineiro(matchVariant(match))) {
    return `
    <div class="center-vira-pedestal center-fixed-manilhas">
      <span class="table-vira-label">${escapeHtml(t("game_fixed_manilhas"))}</span>
      <div class="fixed-manilha-row" aria-label="${escapeHtml(t("game_fixed_manilhas_detail"))}">
        ${MINEIRO_MANILHAS.map((card) => `<span class="fixed-manilha-card" title="${escapeHtml(card.nickname)}">${renderCard(card, "tiny", true)}<small>${escapeHtml(card.nickname)}</small></span>`).join('<span class="fixed-manilha-gt" aria-hidden="true">&gt;</span>')}
      </div>
      <span class="manilha-badge">${escapeHtml(t("game_no_vira"))}</span>
    </div>`;
  }
  const vira = match.CurrentHand.Vira;
  if (!vira || !vira.Rank) {
    return "";
  }
  const manilha = match.CurrentHand.Manilha || "-";
  const viraKey = `${match.MatchPoints["0"] || 0}:${match.MatchPoints["1"] || 0}:${vira.Rank}:${vira.Suit}`;
  const isNewVira = state.uiFx.animatedViraKey !== viraKey;
  if (isNewVira) {
    state.uiFx.animatedViraKey = viraKey;
  }
  const revealClass = isNewVira ? " vira-card-reveal" : "";
  const shimmerClass = isNewVira ? " vira-shimmer" : "";
  return `
    <div class="center-vira-pedestal${shimmerClass}">
      <span class="table-vira-label">${escapeHtml(t("game_vira"))}</span>
      <div class="vira-deck-stack">
        <span class="card-back small vira-deck-back" aria-hidden="true"></span>
        <span class="vira-card-wrap${revealClass}">${renderCard(vira, "small")}</span>
      </div>
      <span class="manilha-badge" title="${escapeHtml(t("game_manilha_hint"))}: ${escapeHtml(t("game_manilha_detail"))}"><span aria-hidden="true">★ </span>${escapeHtml(t("game_manilha"))} ${escapeHtml(manilha)}</span>
    </div>
  `;
}

function renderTrickPiles(match: MatchSnapshot): string {
  const localTeamId = localTeam(match);
  const piles = match.TrickPiles || [];
  const renderSide = (team: number, side: string, label: string): string => {
    const teamPiles = piles.filter((pile) => pile.Team === team && pile.Cards.length > 0);
    if (teamPiles.length === 0) {
      return "";
    }
    const packets = teamPiles
      .map((pile, pileIndex) => {
        const cards = pile.Cards.map((played, cardIndex) => {
          const face = played.FaceDown
            ? `<span class="card-back tiny" role="img" aria-label="${escapeHtml(t("game_covered_card"))}"></span>`
            : renderCard(played.Card, "tiny", isManilhaCard(played.Card, matchVariant(match), match.CurrentHand.Manilha), false, matchVariant(match));
          return `<span class="pile-card" style="--pile-card:${cardIndex}">${face}</span>`;
        }).join("");
        return `<div class="trick-pile-packet" style="--pile-index:${pileIndex}" title="${escapeHtml(t("game_trick_label", pile.Round))} · ${escapeHtml(playerName(match, pile.Winner))}">${cards}</div>`;
      })
      .join("");
    return `
      <div class="trick-pile-side trick-pile-${side}">
        <span class="trick-pile-label">${escapeHtml(label)} (${teamPiles.length})</span>
        <div class="trick-pile-stack">${packets}</div>
      </div>
    `;
  };
  return renderSide(localTeamId, "us", t("game_piles_us")) + renderSide(localTeamId === 0 ? 1 : 0, "them", t("game_piles_them"));
}

function renderPlayableCard(
  match: MatchSnapshot,
  card: Card,
  index: number,
  total: number,
  canPlay: boolean,
  canFaceDown: boolean,
  manilhaRank: string,
): string {
  const key = handCardKey(match, card, index);
  const shouldDealIn = consumeCardAnimationKey(key);
  const variant = matchVariant(match);
  const isHiddenOwnCard = !card.Rank || match.CurrentHand.IsMaoDeFerro === true;
  const isManilha = !isHiddenOwnCard && isManilhaCard(card, variant, manilhaRank);
  const classes = [
    "play-card",
    canPlay ? "play-card-playable" : "play-card-locked",
    shouldDealIn ? "deal-in" : "",
  ].filter(Boolean).join(" ");
  const style = `style="--card-index:${index}; --card-total:${total};"`;
  const displayLabel = isHiddenOwnCard
    ? `${t("mao_ferro_hidden_card")} #${index + 1}`
    : cardLabel(card, isManilha, variant);
  const cardFace = isHiddenOwnCard
    ? `<span class="card-back regular" aria-hidden="true"></span>`
    : renderCard(card, "regular", isManilha, true, variant);

  if (!canPlay) {
    return `
      <div class="${classes}" ${style}>
        <button class="card-button lock-card" type="button" disabled aria-label="${escapeHtml(`${displayLabel} — ${t("game_wait")}`)}">${cardFace}</button>
        <div class="play-card-actions">
          <span class="card-caption">${escapeHtml(displayLabel)}</span>
        </div>
      </div>
    `;
  }

  return `
    <div class="${classes}" ${style}>
      <form data-api-action="play" data-form-id="play-${index}">
        <input type="hidden" name="cardIndex" value="${index}">
        <button class="card-button" data-agent-action="play" data-card-index="${index}" type="submit" aria-label="${escapeHtml(`${t("game_play")} ${displayLabel}`)}"${busyAttr(`play-${index}`)}>${cardFace}</button>
      </form>
      <div class="play-card-actions">
        ${canFaceDown
          ? `<form data-api-action="play" data-form-id="play-down-${index}"><input type="hidden" name="cardIndex" value="${index}"><input type="hidden" name="faceDown" value="true"><button class="face-down-pill-btn" data-agent-action="play-down" data-card-index="${index}" type="submit" aria-label="${escapeHtml(`${t("game_face_down")} ${displayLabel}`)}"${busyAttr(`play-down-${index}`)}>${buttonLabel(`play-down-${index}`, t("game_face_down"))}</button></form>`
          : `<span class="card-caption">${escapeHtml(displayLabel)}</span>`}
      </div>
    </div>
  `;
}

function renderTurnControls(canRaise: boolean, matchFinished: boolean, currentStake: number, variant: GameVariant, isAtThreshold = false): string {
  if (matchFinished) {
    return `<form data-api-action="reset" data-form-id="reset"><button class="primary-button" data-agent-action="reset" type="submit"${busyAttr("reset")}>${buttonLabel("reset", t("game_play_again"))}</button></form>`;
  }

  if (!canRaise) {
    return "";
  }

  const targetStake = nextStake(currentStake, variant);
  const label = t("game_ask_raise_btn", raiseLabel(targetStake), targetStake);
  // Paulista only: calling truco on 11 loses the match. In Mineiro the core
  // simply blocks calls in mao de dez/ferro, so no warning is shown.
  const showThresholdWarning = isAtThreshold && !isMineiro(variant);
  const warningText = showThresholdWarning ? t("truco_at_special_warning", specialHandThreshold(variant)) : "";
  const describedByAttr = showThresholdWarning ? ' aria-describedby="truco-threshold-warning"' : "";
  return `
    <div class="control-group">
      <form data-api-action="truco" data-form-id="truco">
        <button class="primary-button truco-call-button" data-agent-action="truco" type="submit" aria-keyshortcuts="t"${describedByAttr}${busyAttr("truco")}><span aria-hidden="true">🔥 </span><kbd class="keycap">T</kbd> ${buttonLabel("truco", label)}</button>
      </form>
      ${showThresholdWarning ? `<p id="truco-threshold-warning" class="truco-threshold-warning" role="note">${escapeHtml(warningText)}</p>` : ""}
    </div>
  `;
}

function renderOverlay(match: MatchSnapshot, localTeamId: number): string {
  return renderEndOfMatchOverlay({
    locale: state.locale,
    youWon: match.WinnerTeam === localTeamId,
    usScore: teamScore(match, localTeamId),
    themScore: teamScore(match, localTeamId === 0 ? 1 : 0),
    online: isOnlineMode(),
    playerName: state.playerName,
    numPlayers: match.NumPlayers,
    variant: matchVariant(match),
    busyForm: state.busyForm,
    canRequestRematch: state.bundle?.ui?.actions?.can_request_rematch,
    series: state.bundle?.series,
    shareStatus: state.shareStatus,
    spectator: state.spectatorMode,
  });
}

function renderFxLayers(): string {
  const now = Date.now();
  const layers: string[] = [];

  if (state.uiFx.trucoCall && state.uiFx.trucoCall.until > now) {
    const actions = state.bundle?.ui?.actions;
    const match = state.bundle?.match;
    let keyHintHtml = "";
    if (actions?.must_respond && match && !match.MatchFinished) {
      const pendingTo = match.PendingRaiseTo || nextStake(match.CurrentHand.Stake, matchVariant(match));
      const nextLevel = nextStake(pendingTo, matchVariant(match));
      const hints: string[] = [];
      if (actions.can_accept) {
        hints.push(`<span><kbd class="keycap">A</kbd> ${escapeHtml(t("game_accept"))}</span>`);
      }
      if (actions.can_ask_or_raise && nextLevel > pendingTo) {
        hints.push(`<span><kbd class="keycap">T</kbd> ${escapeHtml(t("game_raise"))} (${escapeHtml(raiseLabel(nextLevel))} ${nextLevel})</span>`);
      }
      if (actions.can_refuse) {
        hints.push(`<span><kbd class="keycap">R</kbd> ${escapeHtml(t("game_refuse"))}</span>`);
      }
      if (hints.length > 0) {
        keyHintHtml = `<div class="truco-flash-keys">${hints.join("")}</div>`;
      }
    }
    layers.push(`
      <div class="truco-flash-overlay" aria-live="polite" aria-atomic="true">
        <div class="truco-flash-card">
          <div class="truco-flash-text">${escapeHtml(state.uiFx.trucoCall.text)}</div>
          ${state.uiFx.trucoCall.sub ? `<div class="truco-flash-sub">${escapeHtml(state.uiFx.trucoCall.sub)}</div>` : ""}
          ${keyHintHtml}
        </div>
      </div>
    `);
  }

  if (state.uiFx.announcement && state.uiFx.announcement.until > now && !state.bundle?.match?.MatchFinished) {
    const announcement = state.uiFx.announcement;
    const remaining = Math.max(400, announcement.until - now);
    layers.push(`
      <div class="announcement-layer" aria-live="polite" aria-atomic="true">
        <div class="announcement-card announcement-${escapeHtml(announcement.kind)}" style="animation-duration:${remaining}ms">
          <strong>${escapeHtml(announcement.title)}</strong>
          ${announcement.sub ? `<span>${escapeHtml(announcement.sub)}</span>` : ""}
        </div>
      </div>
    `);
  }

  if (state.uiFx.confetti && state.uiFx.confetti.until > now) {
    const reducedMotion = window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
    if (!reducedMotion) {
      const compactViewport = window.innerWidth <= 768;
      const count = compactViewport ? 14 : state.uiFx.confetti.strength > 1 ? 36 : 22;
      const pieces = Array.from({ length: count }, (_, index) => `
        <span class="confetti-piece" style="--piece:${index}; --hue:${(index * 37) % 360}; --drift:${index % 2 === 0 ? 1 : -1};"></span>
      `).join("");
      layers.push(`<div class="confetti-layer" aria-hidden="true">${pieces}</div>`);
    }
  }

  return layers.join("");
}

function renderCard(
  card: Card,
  size: "tiny" | "small" | "regular" = "regular",
  manilha = false,
  decorative = false,
  variant?: GameVariant,
): string {
  const red = card.Suit === "Copas" || card.Suit === "Ouros";
  const classes = [
    "card-face",
    `card-face-${size}`,
    red ? "card-face-red" : "",
    manilha ? "card-face-manilha" : "",
  ].filter(Boolean).join(" ");
  const roleAttrs = decorative
    ? ' aria-hidden="true"'
    : ` role="img" aria-label="${escapeHtml(cardLabel(card, manilha, variant))}"`;
  return `
    <span class="${classes}"${roleAttrs}>
      <span class="card-corner" aria-hidden="true"><b>${escapeHtml(card.Rank)}</b><i>${escapeHtml(suitSymbol(card.Suit))}</i></span>
      <span class="card-center" aria-hidden="true">${escapeHtml(suitSymbol(card.Suit))}</span>
      <span class="card-corner card-corner-bottom" aria-hidden="true"><b>${escapeHtml(card.Rank)}</b><i>${escapeHtml(suitSymbol(card.Suit))}</i></span>
    </span>
  `;
}

function renderMetric(label: string, value: string): string {
  return `<div class="metric"><span>${escapeHtml(label)}</span><strong>${escapeHtml(value)}</strong></div>`;
}

const HIDDEN_EVENT_KINDS = new Set([
  "match_updated",
  "lobby_updated",
  "tick",
  "session_ready",
  "session_closed",
  "locale_changed",
]);

function renderEventFeed(extraLines: string[] = []): string {
  const fromEvents = state.events
    .filter((event) => !HIDDEN_EVENT_KINDS.has(event.kind))
    .map(formatEventLine);
  const localizedExtra = extraLines.map((line) => localizeLogLine(line));
  const lines = localizedExtra.length > 0 ? [...localizedExtra, ...fromEvents.slice(-8)] : fromEvents;
  if (lines.length === 0) {
    return t("game_no_events");
  }
  return lines.slice(-12).join("\n");
}

function formatEventLine(event: RuntimeEvent): string {
  const time = event.timestamp ? event.timestamp.slice(11, 19) : "--:--:--";
  const payload = event.payload || {};
  const kindLabel = t(`event_${event.kind}`);
  const author = typeof payload.author === "string" ? payload.author : "";
  const text = typeof payload.text === "string" ? payload.text : "";
  const message = typeof payload.message === "string" ? payload.message : "";
  const invite = event.kind === "replacement_invite" && typeof payload.invite_key === "string" ? payload.invite_key : "";
  const code = typeof payload.code === "string" ? payload.code : "";
  const seatTag = typeof payload.seat === "number" ? t("event_seat_tag", payload.seat + 1) : "";
  const hostSeatTag = typeof payload.host_seat === "number" ? t("event_host_seat_tag", payload.host_seat + 1) : "";
  const detail = [author && text ? `${author}: ${text}` : "", text && !author ? text : "", code, message, seatTag, hostSeatTag, invite]
    .filter(Boolean)
    .join(" · ");
  return `[${time}] ${kindLabel}${detail ? ` · ${detail}` : ""}`;
}

function localizeLogLine(line: string): string {
  if (line.startsWith("Nova mão de Truco Mineiro")) {
    return t("game_log_new_hand_mineiro");
  }

  const newHand = line.match(/^Nova mão: vira (.+), manilha (.+)\.$/);
  if (newHand) {
    return t("game_log_new_hand", localizeCardText(newHand[1]), newHand[2]);
  }

  const playedFaceDown = line.match(/^(.+) jogou carta virada\.$/);
  if (playedFaceDown) {
    return t("game_log_face_down", playedFaceDown[1]);
  }

  const playedCard = line.match(/^(.+) jogou (.+)\.$/);
  if (playedCard) {
    return t("game_log_played", playedCard[1], localizeCardText(playedCard[2]));
  }

  const acceptedSpecial = line.match(/^(.+) aceitou a Mão de (10|11)! Mão agora vale (\d+) pontos\.$/);
  if (acceptedSpecial) {
    return t("game_log_accept", acceptedSpecial[1], t("mao_special_banner_title", acceptedSpecial[2], acceptedSpecial[3]), acceptedSpecial[3]);
  }

  const ranSpecial = line.match(/^(.+) correu da Mão de (10|11)\.$/);
  if (ranSpecial) {
    return t("game_log_fold", ranSpecial[1]);
  }

  const acceptedRaise = line.match(/^(.+) aceitou (.+)\. Aposta agora vale (\d+)\.$/);
  if (acceptedRaise) {
    return t("game_log_accept", acceptedRaise[1], localizeRaiseText(acceptedRaise[2]), acceptedRaise[3]);
  }

  const foldedRaise = line.match(/^(.+) correu do truco\.$/);
  if (foldedRaise) {
    return t("game_log_fold", foldedRaise[1]);
  }

  const callRaise = line.match(/^(.+) (?:pediu|aumentou para) (truco|seis|nove|dez|doze)!$/i);
  if (callRaise) {
    return t("game_log_call_raise", callRaise[1], localizeRaiseText(callRaise[2]));
  }

  const trickWin = line.match(/^(.+) venceu a (\d+)ª vaza\.$/);
  if (trickWin) {
    return t("game_log_trick_win", trickWin[1], trickWin[2]);
  }

  const trickTie = line.match(/^(\d+)ª vaza empatada\.$/);
  if (trickTie) {
    return t("game_log_trick_tie", trickTie[1]);
  }

  const ferro = line.match(/Mão de Ferro \((\d+) x (\d+)\)/);
  if (ferro) {
    return t("game_log_mao_ferro", ferro[1], ferro[2]);
  }
  if (line.includes("Mão de Ferro")) {
    const variant = state.bundle?.match ? matchVariant(state.bundle.match) : state.variant;
    const threshold = specialHandThreshold(variant);
    return t("game_log_mao_ferro", threshold, threshold);
  }

  // Forma longa antes da curta: o regex curto também casa com a linha
  // completa do core e a truncaria ("...para o time 1! Aceite...").
  const maoSpecialLong = line.match(/^Mão de (10|11) para o time (\d+)! Aceite para jogar valendo (\d+) pontos ou corra \(adversário ganha (\d+) ponto\(s\)\)\.$/);
  if (maoSpecialLong) {
    return t("game_log_mao_special_long", maoSpecialLong[1], maoSpecialLong[2], maoSpecialLong[3], maoSpecialLong[4]);
  }

  const maoSpecial = line.match(/^Mão de (10|11)(?: para (.+)| para o time (\d+)!.*)\.?$/);
  if (maoSpecial) {
    return t("game_log_mao_special", maoSpecial[1], maoSpecial[2] || t("game_trick_team", maoSpecial[3]));
  }

  const handWin = line.match(/^(.+) venceu a mão \(\+(\d+)\)\.$/);
  if (handWin) {
    return t("game_log_hand_win", handWin[1], handWin[2]);
  }

  // Remaining core log lines (internal/truco/game.go) shown in the ticker
  // and the activity/chat drawer during CPU games.
  const entropy = line.match(/^Entropia: ChaCha8\+HKDF-SHA256 \((.+)\)\.$/);
  if (entropy) {
    return t("game_log_entropy", entropy[1]);
  }

  const trickWinAlt = line.match(/^Vaza (\d+): (.+) venceu\.$/);
  if (trickWinAlt) {
    return t("game_log_trick_win", trickWinAlt[2], trickWinAlt[1]);
  }

  const trickTieAlt = line.match(/^Vaza (\d+) empatou\.$/);
  if (trickTieAlt) {
    return t("game_log_trick_tie", trickTieAlt[1]);
  }

  const handTied = line.match(/^Mão encerrada empatada \(3 vazas empatadas\)\. Ninguém pontua\. Placar: (\d+) x (\d+)\.$/);
  if (handTied) {
    return t("game_log_hand_tied", handTied[1], handTied[2]);
  }

  const handPoints = line.match(/^Mão encerrada: time (\d+) ganhou (\d+) ponto\(s\)\. Placar: (\d+) x (\d+)\.$/);
  if (handPoints) {
    return t("game_log_hand_points", handPoints[1], handPoints[2], handPoints[3], handPoints[4]);
  }

  const matchWin = line.match(/^Partida encerrada: time (\d+) venceu!$/);
  if (matchWin) {
    return t("game_log_match_win", matchWin[1]);
  }

  const autoLoss = line.match(/^(.+) pediu truco com 11 pontos! Derrota automática — time (\d+) venceu a partida!$/);
  if (autoLoss) {
    return t("game_log_auto_loss", autoLoss[1], autoLoss[2]);
  }

  return line;
}

function localizeCardText(raw: string): string {
  const card = raw.match(/^(.+) de (Ouros|Espadas|Copas|Paus)$/);
  if (!card) {
    return raw;
  }
  return t("card_of", card[1], t(`suit_${card[2]}`));
}

function localizeRaiseText(raw: string): string {
  switch (raw.toLowerCase()) {
    case "truco":
      return t("raise_3");
    case "seis":
      return t("raise_6");
    case "nove":
      return t("raise_9");
    case "dez":
      return t("raise_10");
    case "doze":
      return t("raise_12");
    default:
      return raw;
  }
}

function needsOfflinePolling(): boolean {
  const match = state.bundle?.match;
  if (!match || match.MatchFinished) {
    return false;
  }
  const turnPlayer = match.Players.find((player) => player.ID === match.TurnPlayer);
  if (turnPlayer?.CPU) {
    return true;
  }
  const actions = state.bundle?.ui?.actions;
  // When waiting on local human input (play card or respond to Truco), no background CPU work is pending.
  if (actions && (actions.can_play_card || actions.must_respond)) {
    return false;
  }
  return true;
}

function syncRefreshLoop(): void {
  window.clearTimeout(refreshTimer);
  if (!state.bundle || document.hidden) {
    stopSSEStream();
    return;
  }
  ensureSSEStream();

  const view = currentView();
  const delays = pollDelaysForTier(connectionMonitor.tier);
  let delay = 0;
  let setupReprobeOnly = false;
  if (state.queue?.phase === "waiting") {
    // Waiting-screen poll: doubles as the queue heartbeat (the server
    // expires entries whose polls stop) and the waiting clock tick.
    delay = delays.queueMs || QUEUE_POLL_MS;
  } else if (isOnlineMode() || state.spectatorMode) {
    const idleMs = Date.now() - state.lastMatchChangeAt;
    // When SSE is OPEN, drop polling to a 10s safety net; fall back immediately otherwise.
    delay = state.streamStatus === "open"
      ? 10000
      : (idleMs > 15000 ? delays.onlineIdleMs : delays.onlineActiveMs);
  } else if (view === "game" && needsOfflinePolling()) {
    delay = delays.offlineCpuMs;
  } else if (view === "setup" && !state.localWasm && state.initialized) {
    if (delays.queueCountsMs > 0) {
      delay = delays.queueCountsMs;
    } else {
      // In very-slow, pause queue-count polling but still run a tiny 11B
      // /api/ping probe periodically so silent network recovery (e.g. on
      // Safari/iOS without navigator.connection change events) resumes counts.
      delay = SETUP_REPROBE_MS;
      setupReprobeOnly = true;
    }
  }
  if (delay === 0) {
    return;
  }
  if (consecutivePollFailures > 0) {
    if (state.queue?.phase === "waiting") {
      // Strictly cap queue retry backoff well below the 30s server heartbeat TTL.
      delay = queueRetryBackoffMs(connectionMonitor.tier, consecutivePollFailures);
    } else if (!setupReprobeOnly) {
      delay = Math.max(delay, pollRetryBackoffMs(connectionMonitor.tier, consecutivePollFailures));
    }
  }

  refreshTimer = window.setTimeout(async () => {
    const pollEpoch = sessionEpoch;
    pollAbortController?.abort();
    const controller = new AbortController();
    pollAbortController = controller;
    try {
      if (document.hidden) {
        return;
      }
      // Do not poll new snapshots from the backend while a trick resolution hold is playing out on screen
      if (state.uiFx.trickReveal && state.uiFx.trickReveal.until > Date.now()) {
        syncRefreshLoop();
        return;
      }
      const prevViewSig = state.viewSig;
      const prevFxSig = state.fxSig;
      if (state.queue?.phase === "waiting") {
        await pollQueueStatus(controller.signal);
        if (pollEpoch !== sessionEpoch || controller.signal.aborted) {
          return;
        }
      } else if (setupReprobeOnly && currentView() === "setup" && !isOnlineMode() && !state.localWasm) {
        await probeConnectionPing(true);
        if (pollEpoch !== sessionEpoch || controller.signal.aborted) {
          return;
        }
        if (pollDelaysForTier(connectionMonitor.tier).queueCountsMs > 0) {
          await refreshPublicQueueCounts(controller.signal);
        }
        syncRefreshLoop();
        return;
      } else if (currentView() === "setup" && !isOnlineMode() && !state.localWasm) {
        await refreshPublicQueueCounts(controller.signal);
        if (pollEpoch !== sessionEpoch || controller.signal.aborted) {
          return;
        }
        syncRefreshLoop();
        return;
      } else if (shouldNudgeCpu()) {
        const result = await sendRequest("autoCpuLoopTick", undefined, { signal: controller.signal });
        if (pollEpoch !== sessionEpoch || controller.signal.aborted) {
          return;
        }
        if (result.ok) {
          updateStateFromResult(result);
        }
      } else {
        await syncSnapshot({ withEvents: true, signal: controller.signal });
        if (pollEpoch !== sessionEpoch || controller.signal.aborted) {
          return;
        }
      }
      consecutivePollFailures = 0;
      state.error = "";
      if (computeViewSignature() !== prevViewSig || computeFxSignature() !== prevFxSig) {
        render();
      } else {
        updatePerfTelemetry();
        syncRefreshLoop();
      }
    } catch (error) {
      if ((error instanceof DOMException && error.name === "AbortError") || controller.signal.aborted || pollEpoch !== sessionEpoch) {
        return;
      }
      consecutivePollFailures += 1;
      state.error = errorMessage(error);
      render();
      // Keep polling with bounded exponential backoff so transient carrier NAT
      // or cellular drops recover automatically without requiring user action.
      syncRefreshLoop();
    } finally {
      if (pollAbortController === controller) {
        pollAbortController = null;
      }
    }
  }, delay);
}

function shouldNudgeCpu(): boolean {
  if (isOnlineMode() || currentView() !== "game") {
    return false;
  }
  const match = state.bundle?.match;
  if (!match || match.MatchFinished) {
    return false;
  }
  const actions = state.bundle?.ui?.actions;
  if (actions && (actions.can_play_card || actions.must_respond)) {
    return false;
  }
  const localId = match.CurrentPlayerIdx;
  const localTeamId = localTeam(match);
  if (match.PendingRaiseFor === localTeamId) {
    return false;
  }
  const actor = match.Players.find((player) => player.ID === match.TurnPlayer);
  if (!actor || !actor.CPU || actor.ID === localId) {
    return false;
  }
  return Date.now() - state.lastMatchChangeAt > 4200;
}

function computeViewSignature(): string {
  const now = Date.now();
  const trickHoldActive = state.uiFx.trickReveal !== null && state.uiFx.trickReveal.until > now;
  const match = activeDisplayMatch();
  const actions = state.bundle?.ui?.actions;
  const lobby = state.bundle?.lobby;
  const conn = state.bundle?.connection;

  let matchPart = "";
  if (match) {
    const handCards = match.Players.map((p) => `${p.ID}:${p.Hand.length}:${p.ID === match.CurrentPlayerIdx ? p.Hand.map((c) => `${c.Rank}${c.Suit[0] || ""}`).join(",") : ""}`).join("|");
    const roundCards = match.CurrentHand.RoundCards.map((rc) => `${rc.PlayerID}${rc.FaceDown ? "d" : `${rc.Card.Rank}${rc.Card.Suit[0] || ""}`}`).join(",");
    matchPart = [
      match.Variant || "",
      match.NumPlayers,
      match.TurnPlayer,
      match.CurrentPlayerIdx,
      match.CurrentHand.Round,
      match.CurrentHand.Stake,
      match.CurrentHand.Vira.Rank,
      match.CurrentHand.Vira.Suit,
      match.CurrentHand.Manilha,
      match.CurrentHand.TrickResults.join(","),
      match.PendingRaiseFor,
      match.PendingRaiseTo,
      match.CurrentHand.IsMaoDeOnze ? 1 : 0,
      match.CurrentHand.IsMaoDeFerro ? 1 : 0,
      match.CurrentHand.MaoDeOnzePending ? 1 : 0,
      match.MatchPoints["0"] || 0,
      match.MatchPoints["1"] || 0,
      match.MatchFinished ? 1 : 0,
      match.WinnerTeam,
      match.LastTrickSeq,
      match.TrickPiles.length,
      match.Logs.length,
      handCards,
      roundCards,
    ].join(";");
  }

  let lobbyPart = "";
  if (lobby) {
    const slots = (state.bundle?.ui?.lobby_slots || [])
      .map((s) => `${s.seat}:${s.name || ""}:${s.status || ""}:${s.is_connected ? 1 : 0}:${s.is_host ? 1 : 0}:${s.is_permanent_cpu ? 1 : 0}:${s.is_provisional_cpu ? 1 : 0}:${s.can_vote_host ? 1 : 0}:${s.can_request_replacement ? 1 : 0}`)
      .join(",");
    lobbyPart = `${lobby.invite_key || ""};${lobby.variant || ""};${lobby.started ? 1 : 0};${lobby.host_seat};${slots}`;
  }

  const actionPart = actions
    ? `${actions.can_play_card ? 1 : 0}${actions.can_play_face_down ? 1 : 0}${actions.can_ask_or_raise ? 1 : 0}${actions.must_respond ? 1 : 0}${actions.can_accept ? 1 : 0}${actions.can_refuse ? 1 : 0}${actions.can_new_hand ? 1 : 0}`
    : "";

  return [
    state.bundle?.mode || "",
    matchPart,
    lobbyPart,
    actionPart,
    conn?.status || "",
    trickHoldActive ? state.uiFx.trickReveal?.seq : 0,
    state.uiFx.scoreAnim && state.uiFx.scoreAnim.until > now ? state.uiFx.scoreAnim.id : 0,
    state.uiFx.stakeAnim && state.uiFx.stakeAnim.until > now ? state.uiFx.stakeAnim.id : 0,
    state.uiFx.callTransition && state.uiFx.callTransition.until > now ? state.uiFx.callTransition.id : 0,
    state.uiFx.turnHandoffUntil > now ? 1 : 0,
    state.events.length,
    state.error,
    state.busyForm,
    state.locale,
    state.initialized ? 1 : 0,
    state.boot.stages.map((entry) => `${entry.id}:${entry.status}:${entry.fraction}`).join(","),
    state.boot.failedStage || "",
    state.boot.error,
    state.drawerOpen ? 1 : 0,
    state.hasUnreadDrawer ? 1 : 0,
    state.onlineTab,
    state.variant,
    state.soundOn ? 1 : 0,
    state.tutorialOpen ? 1 : 0,
    state.tutorialLang,
    state.privacyOpen ? 1 : 0,
    state.privacyLang,
    state.cpuProfile,
    state.signalPopoverOpen ? 1 : 0,
    state.activeSignalBadge && state.activeSignalBadge.until > now ? `${state.activeSignalBadge.seat}:${state.activeSignalBadge.text}` : "",
    state.spectatorMode ? 1 : 0,
    state.spectatorCount,
    state.spectatorLinkCopied ? 1 : 0,
    state.shareStatus,
    state.streamStatus,
    state.bundle?.series ? `${state.bundle.series.team0_wins}:${state.bundle.series.team1_wins}:${state.bundle.series.rematch_needed || 0}:${(state.bundle.series.rematch_votes || []).join(",")}` : "",
    state.turnTimer?.active ? `${state.turnTimer.seat}:${Math.max(0, state.turnTimer.remainingSeconds - Math.floor((now - state.turnTimerReceivedAt) / 1000))}` : "",
    state.matchStartedSeen ? 1 : 0,
    currentView(),
    state.agentTab,
    state.agentMode ? 1 : 0,
    state.agentSetupOpen ? 1 : 0,
    state.openAgentPanel ? 1 : 0,
    state.pendingInvite,
    `${state.inviteMeta.hostName}|${state.inviteMeta.variant}|${state.inviteMeta.numPlayers}`,
    state.inviteRole,
    state.inviteRoleNotice,
    state.queue && !state.privacyOpen
      ? `${state.queue.phase};${state.queue.variant};${state.queue.numPlayers};${state.queue.position};${state.queue.waitingCount};${state.queue.waitedSeconds};${state.queue.timedOut ? 1 : 0};${state.queue.error}`
      : "",
    state.queueCounts
      ? `${state.queueCounts.paulista["2"]},${state.queueCounts.paulista["4"]}|${state.queueCounts.mineiro["2"]},${state.queueCounts.mineiro["4"]}`
      : "",
    netModeUX.show2GBadge ? 1 : 0,
    activeNetModeNotice(netModeUX, now) !== "none" ? netModeUX.noticeSeq : 0,
  ].join("##");
}

function computeFxSignature(): string {
  const now = Date.now();
  return [
    state.uiFx.trucoCall && state.uiFx.trucoCall.until > now ? state.uiFx.trucoCall.id : 0,
    state.uiFx.announcement && state.uiFx.announcement.until > now ? state.uiFx.announcement.id : 0,
    state.uiFx.confetti && state.uiFx.confetti.until > now ? state.uiFx.confetti.id : 0,
    state.bundle?.match?.MatchFinished === true ? 1 : 0,
  ].join(":");
}

function updatePerfTelemetry(): void {
  const domCount = document.getElementsByTagName("*").length;
  const mem = (performance as Performance & { memory?: ChromePerformanceMemory }).memory;
  const usedMB = mem ? (mem.usedJSHeapSize / 1048576).toFixed(2) : "n/a";
  const totalMB = mem ? (mem.totalJSHeapSize / 1048576).toFixed(2) : "n/a";
  const vp = `${window.innerWidth}x${window.innerHeight}`;

  root.dataset.perfDom = String(domCount);
  root.dataset.perfHeapMb = usedMB;
  root.dataset.perfHeapTotalMb = totalMB;
  root.dataset.perfApiCalls = String(apiCallCount);
  root.dataset.perfViewport = vp;
  root.dataset.perfNetTier = connectionMonitor.tier;

  if (perfHudEl) {
    perfHudEl.textContent = `RAM(JS): ${usedMB}/${totalMB} MB | DOM: ${domCount} | API: ${apiCallCount} | Net: ${connectionMonitor.tier} | ${vp}`;
  }
}

function newHandBannerSub(match: MatchSnapshot): string {
  return isMineiro(matchVariant(match))
    ? t("banner_new_hand_mineiro")
    : t("banner_new_hand", cardLabel(match.CurrentHand.Vira), match.CurrentHand.Manilha || "-");
}

function updateVisualFx(
  previousMatch: MatchSnapshot | undefined,
  nextMatch: MatchSnapshot | undefined,
  newEvents: RuntimeEvent[],
): void {
  if (newEvents.some((event) => isIntenseEvent(event))) {
    triggerShake(300);
    triggerPulse(320);
  }

  if (!nextMatch) {
    return;
  }

  const now = Date.now();
  const variant = matchVariant(nextMatch);
  const threshold = specialHandThreshold(variant);
  const nextRound = nextMatch.CurrentHand.RoundCards || [];
  const previousRound = previousMatch?.CurrentHand.RoundCards || [];
  if (nextRound.length > previousRound.length) {
    triggerPulse(280);
  }

  const mao11Key = nextMatch.CurrentHand.MaoDeOnzePending
    ? `${handIdentity(nextMatch)}:${nextMatch.CurrentHand.MaoDeOnzeTeam}`
    : "";
  if (mao11Key && mao11Key !== state.uiFx.lastMao11Key) {
    state.uiFx.lastMao11Key = mao11Key;
    fxSeq++;
    state.uiFx.callTransition = { id: fxSeq, kind: "mao11", until: now + 380 };
    const isUs = nextMatch.CurrentHand.MaoDeOnzeTeam === localTeam(nextMatch);
    showAnnouncement(
      t("banner_mao_special_title", threshold),
      isUs
        ? t("banner_mao_special_sub_us", specialHandPlayStake(variant))
        : t("banner_mao_special_sub_them", threshold),
      "mao11",
      1400,
    );
    triggerPulse(320);
    tableSounds.play({ kind: "special", ferro: false }, 200);
  }

  const maoFerroKey = nextMatch.CurrentHand.IsMaoDeFerro ? handIdentity(nextMatch) : "";
  if (maoFerroKey && maoFerroKey !== state.uiFx.lastMaoFerroKey) {
    state.uiFx.lastMaoFerroKey = maoFerroKey;
    fxSeq++;
    state.uiFx.callTransition = { id: fxSeq, kind: "mao_ferro", until: now + 380 };
    showAnnouncement(t("banner_mao_ferro_title"), t("banner_mao_ferro_sub", threshold, threshold), "mao-ferro", 1500);
    triggerShake(300);
    tableSounds.play({ kind: "special", ferro: true }, 200);
  }

  if (nextMatch.PendingRaiseFor >= 0) {
    const pendingTo = nextMatch.PendingRaiseTo || nextStake(nextMatch.CurrentHand.Stake, variant);
    const signal = `${nextMatch.PendingRaiseFor}:${pendingTo}:${nextMatch.CurrentHand.Round}:${nextMatch.CurrentHand.Turn}`;
    const pendingChanged = previousMatch?.PendingRaiseFor !== nextMatch.PendingRaiseFor
      || previousMatch?.PendingRaiseTo !== nextMatch.PendingRaiseTo;
    if (pendingChanged && signal !== state.uiFx.lastRaiseSignal) {
      const requester = nextMatch.CurrentHand.RaiseRequester >= 0
        ? playerName(nextMatch, nextMatch.CurrentHand.RaiseRequester)
        : "";
      showTrucoCallFlash(raiseLabel(pendingTo), requester);
      fxSeq++;
      state.uiFx.stakeAnim = { id: fxSeq, kind: "raise", until: now + 380 };
      state.uiFx.callTransition = { id: fxSeq, kind: "truco", until: now + 380 };
      state.uiFx.lastRaiseSignal = signal;
      const requesterTeam = nextMatch.CurrentHand.RaiseRequester >= 0
        ? nextMatch.Players.find((player) => player.ID === nextMatch.CurrentHand.RaiseRequester)?.Team
        : undefined;
      tableSounds.play({
        kind: "raise",
        level: Math.max(1, stakeLadder(variant).indexOf(pendingTo)),
        byUs: requesterTeam !== undefined
          ? requesterTeam === localTeam(nextMatch)
          : nextMatch.PendingRaiseFor !== localTeam(nextMatch),
      });
    }
  }

  if (!previousMatch) {
    state.uiFx.prevTrickResults = [...nextMatch.CurrentHand.TrickResults];
    return;
  }

  // Card slaps: every card that landed since the previous snapshot. On a
  // trick resolution the final card only survives in LastTrickCards.
  const trickResolvedForSound = nextMatch.LastTrickSeq > previousMatch.LastTrickSeq
    && nextMatch.LastTrickCards.length > 0;
  const landedCards = trickResolvedForSound && previousRound.length < nextMatch.NumPlayers
    ? [nextMatch.LastTrickCards[nextMatch.LastTrickCards.length - 1]]
    : handIdentity(previousMatch) === handIdentity(nextMatch) && nextRound.length > previousRound.length
      ? nextRound.slice(previousRound.length)
      : [];
  landedCards.forEach((played, index) => {
    const manilha = !played.FaceDown
      && isManilhaCard(played.Card, variant, previousMatch.CurrentHand.Manilha);
    tableSounds.play({
      kind: "card",
      own: played.PlayerID === nextMatch.CurrentPlayerIdx,
      manilha,
      zap: manilha && played.Card.Suit === "Paus",
    }, index * 90);
  });

  // A fresh hand was dealt (not the first snapshot, not match end): the
  // shuffle riffle lands after any hand-end sting from the same update.
  const handScoredForSound = teamScore(nextMatch, localTeam(nextMatch)) > teamScore(previousMatch, localTeam(nextMatch))
    || teamScore(nextMatch, localTeam(nextMatch) === 0 ? 1 : 0) > teamScore(previousMatch, localTeam(nextMatch) === 0 ? 1 : 0);
  if (
    handIdentity(previousMatch) !== handIdentity(nextMatch)
    && !nextMatch.MatchFinished
    && nextMatch.CurrentHand.Round === 1
    && nextRound.length === 0
  ) {
    tableSounds.play({ kind: "deal" }, handScoredForSound ? 950 : 0);
  }

  if (previousMatch.TurnPlayer !== nextMatch.CurrentPlayerIdx && nextMatch.TurnPlayer === nextMatch.CurrentPlayerIdx && !nextMatch.MatchFinished) {
    state.uiFx.turnHandoffUntil = now + 340;
    if (nextMatch.PendingRaiseFor < 0) {
      tableSounds.play({ kind: "turn" }, 240);
    }
  }

  const localTeamId = localTeam(nextMatch);
  const opponentTeamId = localTeamId === 0 ? 1 : 0;
  const usDelta = teamScore(nextMatch, localTeamId) - teamScore(previousMatch, localTeamId);
  const themDelta = teamScore(nextMatch, opponentTeamId) - teamScore(previousMatch, opponentTeamId);
  const handScored = usDelta > 0 || themDelta > 0;
  const trickResolved = nextMatch.LastTrickSeq > previousMatch.LastTrickSeq && nextMatch.LastTrickCards.length > 0;

  if (
    previousMatch.PendingRaiseFor >= 0
    && nextMatch.PendingRaiseFor < 0
    && !handScored
    && nextMatch.CurrentHand.Stake > previousMatch.CurrentHand.Stake
  ) {
    fxSeq++;
    state.uiFx.stakeAnim = { id: fxSeq, kind: "accepted", until: now + 380 };
    state.uiFx.callTransition = { id: fxSeq, kind: "accepted", until: now + 380 };
    showAnnouncement(
      t("banner_truco_accepted", nextMatch.CurrentHand.Stake),
      t("banner_truco_accepted_sub", nextMatch.CurrentHand.Stake),
      "accepted",
      1250,
    );
    triggerPulse(320);
    tableSounds.play({ kind: "accept", byUs: previousMatch.PendingRaiseFor === localTeamId });
  }

  if (trickResolved) {
    const holdMatch = handScored ? buildTrickHoldSnapshot(previousMatch, nextMatch) : null;
    state.uiFx.trickReveal = {
      seq: nextMatch.LastTrickSeq,
      cards: nextMatch.LastTrickCards,
      winner: nextMatch.LastTrickWinner,
      team: nextMatch.LastTrickTeam,
      tie: nextMatch.LastTrickTie,
      round: nextMatch.LastTrickRound,
      manilha: previousMatch.CurrentHand.Manilha,
      variant: matchVariant(previousMatch),
      until: now + 380,
      holdMatch,
    };

    if (handScored) {
      const sub = nextMatch.MatchFinished
        ? ""
        : newHandBannerSub(nextMatch);
      const scoreAnim = usDelta > 0
        ? { side: "us" as const, from: teamScore(previousMatch, localTeamId), to: teamScore(nextMatch, localTeamId), delta: usDelta }
        : { side: "them" as const, from: teamScore(previousMatch, opponentTeamId), to: teamScore(nextMatch, opponentTeamId), delta: themDelta };
      state.uiFx.pendingHandBanner = {
        title: usDelta > 0 ? t("banner_hand_us", usDelta) : t("banner_hand_them", themDelta),
        sub,
        kind: usDelta > 0 ? "hand-us" : "hand-them",
        durationMs: 2200,
        confettiMs: nextMatch.MatchFinished ? 2600 : usDelta > 0 ? 1300 : 0,
        scoreAnim,
      };
    } else {
      const trickTitle = nextMatch.LastTrickTie
        ? t("trick_tie", nextMatch.LastTrickRound)
        : t("trick_win", playerName(nextMatch, nextMatch.LastTrickWinner), nextMatch.LastTrickRound);
      showAnnouncement(trickTitle, "", nextMatch.LastTrickTie ? "tie" : "trick", 1200);
    }
    if (handScored) {
      tableSounds.play(
        nextMatch.MatchFinished
          ? { kind: "match", result: usDelta > 0 ? "us" : "them" }
          : { kind: "hand", result: usDelta > 0 ? "us" : "them" },
        320,
      );
    } else {
      tableSounds.play({
        kind: "trick",
        result: nextMatch.LastTrickTie ? "tie" : nextMatch.LastTrickTeam === localTeamId ? "us" : "them",
      }, 320);
    }
    state.uiFx.prevTrickResults = [...nextMatch.CurrentHand.TrickResults];
    return;
  }

  if (handScored) {
    // Hand ended without a trick resolution (someone folded to Truco or Mao de 11)
    const foldedCall = previousMatch.PendingRaiseFor >= 0 || previousMatch.CurrentHand.MaoDeOnzePending;
    const winnerDelta = usDelta > 0 ? usDelta : themDelta;
    const newHandSub = nextMatch.MatchFinished
      ? ""
      : newHandBannerSub(nextMatch);
    const sub = foldedCall
      ? [t("banner_fold_sub", winnerDelta), newHandSub].filter(Boolean).join(" · ")
      : newHandSub;
    if (foldedCall) {
      // Somebody ran from the raise (or from mão de onze/dez).
      tableSounds.play({ kind: "fold", byUs: themDelta > 0 });
    }
    tableSounds.play(
      nextMatch.MatchFinished
        ? { kind: "match", result: usDelta > 0 ? "us" : "them" }
        : { kind: "hand", result: usDelta > 0 ? "us" : "them" },
      foldedCall ? 300 : 0,
    );
    if (usDelta > 0) {
      triggerScoreAnim("us", teamScore(previousMatch, localTeamId), teamScore(nextMatch, localTeamId), usDelta);
      showAnnouncement(t("banner_hand_us", usDelta), sub, "hand-us", 2200);
      triggerConfetti(nextMatch.MatchFinished ? 2600 : 1300, nextMatch.MatchFinished ? 2 : 1);
    } else {
      triggerScoreAnim("them", teamScore(previousMatch, opponentTeamId), teamScore(nextMatch, opponentTeamId), themDelta);
      showAnnouncement(t("banner_hand_them", themDelta), sub, "hand-them", 2200);
    }
  } else if (!previousMatch.MatchFinished && nextMatch.MatchFinished) {
    triggerConfetti(2600, 2);
    triggerShake(300);
    tableSounds.play({ kind: "match", result: nextMatch.WinnerTeam === localTeamId ? "us" : "them" });
  }

  state.uiFx.prevTrickResults = [...nextMatch.CurrentHand.TrickResults];
}

function buildTrickHoldSnapshot(previousMatch: MatchSnapshot, nextMatch: MatchSnapshot): MatchSnapshot {
  const lastCards = nextMatch.LastTrickCards || [];
  const finalPlayed = lastCards[lastCards.length - 1];
  const players = previousMatch.Players.map((player) => {
    if (!finalPlayed || player.ID !== finalPlayed.PlayerID) {
      return { ...player, Hand: [...player.Hand] };
    }
    const remaining = [...player.Hand];
    const matchIdx = remaining.findIndex(
      (c) => c.Rank === finalPlayed.Card.Rank && c.Suit === finalPlayed.Card.Suit,
    );
    if (matchIdx >= 0) {
      remaining.splice(matchIdx, 1);
    } else if (remaining.length > 0) {
      remaining.pop();
    }
    return { ...player, Hand: remaining };
  });

  const trickResult = nextMatch.LastTrickTie ? -1 : nextMatch.LastTrickTeam;
  return {
    ...previousMatch,
    Players: players,
    CurrentHand: {
      ...previousMatch.CurrentHand,
      RoundCards: [],
      TrickResults: [...previousMatch.CurrentHand.TrickResults, trickResult],
      PendingRaiseFor: -1,
    },
    PendingRaiseFor: -1,
    LastTrickCards: nextMatch.LastTrickCards,
    LastTrickSeq: nextMatch.LastTrickSeq,
    LastTrickTeam: nextMatch.LastTrickTeam,
    LastTrickWinner: nextMatch.LastTrickWinner,
    LastTrickTie: nextMatch.LastTrickTie,
    LastTrickRound: nextMatch.LastTrickRound,
    Logs: nextMatch.Logs,
  };
}

function consumeCardAnimationKey(key: string): boolean {
  if (state.uiFx.animatedCardKeys.has(key)) {
    return false;
  }
  state.uiFx.animatedCardKeys.add(key);
  if (state.uiFx.animatedCardKeys.size > 80) {
    const first = state.uiFx.animatedCardKeys.values().next().value;
    if (first) {
      state.uiFx.animatedCardKeys.delete(first);
    }
  }
  return true;
}

function isIntenseEvent(event: RuntimeEvent): boolean {
  const payload = event.payload || {};
  const author = typeof payload.author === "string" ? payload.author : "";
  const message = typeof payload.message === "string" ? payload.message : "";
  const text = typeof payload.text === "string" ? payload.text : "";
  const content = `${event.kind} ${author} ${message} ${text}`.toLowerCase();
  return content.includes("truco")
    || content.includes("seis")
    || content.includes("doze")
    || content.includes("raise")
    || content.includes("refuse")
    || content.includes("accept");
}

function triggerShake(durationMs: number): void {
  if (shouldReduceEffects()) {
    return;
  }
  window.clearTimeout(shakeTimeout);
  viewLayer.classList.add("fx-shake");
  shakeTimeout = window.setTimeout(() => {
    viewLayer.classList.remove("fx-shake");
  }, durationMs);
}

function triggerPulse(durationMs: number): void {
  if (shouldReduceEffects()) {
    return;
  }
  window.clearTimeout(pulseTimeout);
  viewLayer.classList.add("fx-pulse");
  pulseTimeout = window.setTimeout(() => {
    viewLayer.classList.remove("fx-pulse");
  }, durationMs);
}

function triggerScoreAnim(side: "us" | "them", from: number, to: number, delta: number): void {
  fxSeq++;
  state.uiFx.scoreAnim = {
    id: fxSeq,
    side,
    from: Math.max(0, from),
    to: Math.min(MATCH_TARGET_POINTS, to),
    delta,
    until: Date.now() + 1850,
  };
}

function triggerConfetti(durationMs: number, strength: number): void {
  if (shouldReduceEffects()) {
    return;
  }
  fxSeq++;
  state.uiFx.confetti = {
    id: fxSeq,
    strength,
    until: Date.now() + durationMs,
  };
}

function showTrucoCallFlash(callLabel: string, requesterName: string): void {
  fxSeq++;
  state.uiFx.trucoCall = {
    id: fxSeq,
    text: `${callLabel.toUpperCase()}!`,
    sub: requesterName ? t("game_call_banner_title", requesterName, callLabel) : "",
    until: Date.now() + 1100,
  };
  triggerShake(300);
  triggerPulse(320);
}

function showAnnouncement(title: string, sub: string, kind: string, durationMs: number): void {
  fxSeq++;
  state.uiFx.announcement = {
    id: fxSeq,
    title,
    sub,
    kind,
    until: Date.now() + durationMs,
  };
}

function localeOptions(active: LocaleCode): string {
  return [
    ["pt-BR", "Português (BR)"],
    ["en-US", "English (US)"],
  ]
    .map(([value, label]) => `<option value="${value}"${active === value ? " selected" : ""}>${label}</option>`)
    .join("");
}

function extractInviteFromLocation(): string {
  const params = new URLSearchParams(window.location.search);
  return (params.get("convite") || params.get("invite") || "").trim();
}

function clearInviteFromUrl(): void {
  const url = new URL(window.location.href);
  const inviteParams = ["convite", "invite", "anfitriao", "host", "variante", "variant", "jogadores", "players"];
  let changed = false;
  for (const param of inviteParams) {
    if (url.searchParams.has(param)) {
      url.searchParams.delete(param);
      changed = true;
    }
  }
  const hashRaw = url.hash.startsWith("#") ? url.hash.slice(1) : url.hash;
  if (hashRaw && /(^|&)(anfitriao|host|variante|variant|jogadores|players)=/.test(hashRaw)) {
    url.hash = "";
    changed = true;
  }
  if (changed) {
    window.history.replaceState({}, "", url.toString());
  }
}

function normalizeInviteInput(raw: string): string {
  const trimmed = raw.trim();
  if (!trimmed) {
    return "";
  }
  if (/^https?:\/\//i.test(trimmed)) {
    try {
      const parsed = new URL(trimmed);
      const fromParam = parsed.searchParams.get("convite") || parsed.searchParams.get("invite");
      if (fromParam && fromParam.trim()) {
        return fromParam.trim();
      }
    } catch {
      // keep trimmed string
    }
  }
  return trimmed;
}

function formPayload(form: HTMLFormElement): Record<string, unknown> {
  const payload: Record<string, unknown> = {};
  const data = new FormData(form);
  data.forEach((value, key) => {
    if (typeof value !== "string") {
      return;
    }
    if (key === "key") {
      payload[key] = normalizeInviteInput(value);
      return;
    }
    if (key === "faceDown") {
      payload[key] = value === "true";
      return;
    }
    if ((key === "cardIndex" || key === "numPlayers" || key === "slot") && /^-?\d+$/.test(value)) {
      payload[key] = Number.parseInt(value, 10);
      return;
    }
    payload[key] = value;
  });
  return payload;
}

function persistInputs(payload: Record<string, unknown>): void {
  if (typeof payload.name === "string" && payload.name.trim() !== "") {
    state.playerName = payload.name.trim();
    localStorage.setItem(PLAYER_KEY, state.playerName);
  }
  if (typeof payload.variant === "string" && payload.variant) {
    state.variant = normalizeVariant(payload.variant);
    localStorage.setItem(VARIANT_KEY, state.variant);
  }
  if (typeof payload.relay_url === "string") {
    state.relayURL = payload.relay_url;
    localStorage.setItem(RELAY_KEY, state.relayURL);
  }
}

async function copyInvite(button: HTMLElement): Promise<void> {
  const value = button.dataset.copyText || "";
  if (!value) {
    return;
  }
  const copied = await writeClipboard(value);
  if (!copied) {
    return;
  }
  button.classList.add("copy-flash");
  window.setTimeout(() => {
    button.classList.remove("copy-flash");
  }, 1000);
  const doneText = button.dataset.copyDone || t("copy_done");
  announceSR(doneText, false);
  if (button.tagName === "BUTTON") {
    const labelTarget = button.querySelector<HTMLElement>("span") || button;
    const label = button.dataset.origLabel || labelTarget.textContent || t("invite_copy");
    button.dataset.origLabel = label;
    labelTarget.textContent = doneText;
    window.setTimeout(() => {
      labelTarget.textContent = button.dataset.origLabel || label;
    }, 1200);
  }
}

async function writeClipboard(value: string): Promise<boolean> {
  if (navigator.clipboard) {
    try {
      await navigator.clipboard.writeText(value);
      return true;
    } catch {
      // fall through to the legacy path
    }
  }
  const helper = document.createElement("textarea");
  helper.value = value;
  helper.setAttribute("readonly", "");
  helper.style.position = "fixed";
  helper.style.opacity = "0";
  document.body.appendChild(helper);
  helper.select();
  let ok = false;
  try {
    ok = document.execCommand("copy");
  } catch {
    ok = false;
  }
  helper.remove();
  return ok;
}

function busyAttr(formId: string): string {
  return state.busyForm === formId ? " disabled" : "";
}

function buttonLabel(formId: string, label: string): string {
  return state.busyForm === formId ? t("button_busy") : label;
}

function lastTrickCopy(match: MatchSnapshot): string {
  if (match.LastTrickRound <= 0) {
    return t("status_idle");
  }
  if (match.LastTrickTie) {
    return t("trick_tie", match.LastTrickRound);
  }
  return t("trick_win", playerName(match, match.LastTrickWinner), match.LastTrickRound);
}

function handIdentity(match: MatchSnapshot): string {
  return `${matchVariant(match)}:${match.MatchPoints["0"] || 0}:${match.MatchPoints["1"] || 0}:${match.CurrentHand.Dealer}:${match.CurrentHand.Vira.Rank}:${match.CurrentHand.Vira.Suit}`;
}

function handCardKey(match: MatchSnapshot, card: Card, index = 0): string {
  return `deal:${handIdentity(match)}:${index}:${card.Rank}:${card.Suit}`;
}

function roundCardKey(match: MatchSnapshot, played: PlayedCard, index: number): string {
  return `play:${handIdentity(match)}:${match.CurrentHand.Round}:${index}:${played.PlayerID}:${played.Card.Rank}:${played.Card.Suit}:${played.FaceDown ? "down" : "up"}`;
}

function playerName(match: MatchSnapshot, playerId: number): string {
  return match.Players.find((player) => player.ID === playerId)?.Name || "?";
}

function teamScore(match: MatchSnapshot, team: number): number {
  return match.MatchPoints[String(team)] || 0;
}

function localTeam(match: MatchSnapshot): number {
  return match.Players.find((player) => player.ID === match.CurrentPlayerIdx)?.Team || 0;
}

function nextStake(current: number, variant: GameVariant): number {
  return nextStakeFor(variant, current);
}

function raiseLabel(value: number): string {
  switch (value) {
    case 3:
      return t("raise_3");
    case 4:
      return t("raise_4");
    case 6:
      return t("raise_6");
    case 9:
      return t("raise_9");
    case 10:
      return t("raise_10");
    case 12:
      return t("raise_12");
    default:
      return String(value);
  }
}

function formatConnectionStatus(status: string): string {
  switch (status) {
    case "host_lobby":
      return t("lobby_status_host_lobby");
    case "client_lobby":
      return t("lobby_status_client_lobby");
    case "host_match":
    case "client_match":
      return t("lobby_status_online_match");
    default:
      return status;
  }
}

function formatRoleLabel(role: string): string {
  switch (role) {
    case "partner":
      return t("role_partner");
    case "opponent":
      return t("role_opponent");
    default:
      return t("role_auto");
  }
}

function cardLabel(card: Card, manilha = false, variant?: GameVariant): string {
  if (!card || !card.Rank) {
    return t("game_covered_card");
  }
  const base = t("card_of", card.Rank, t(`suit_${card.Suit}`));
  if (!manilha) {
    return base;
  }
  if (variant && isMineiro(variant)) {
    const fixed = MINEIRO_MANILHAS.find((m) => m.Rank === card.Rank && m.Suit === card.Suit);
    if (fixed) {
      return `${base} (${t("a11y_manilha_tag")} — ${fixed.nickname})`;
    }
  }
  return `${base} (${t("a11y_manilha_tag")})`;
}

function suitSymbol(suit: string): string {
  switch (suit) {
    case "Ouros":
      return "♦";
    case "Espadas":
      return "♠";
    case "Copas":
      return "♥";
    case "Paus":
      return "♣";
    default:
      return "?";
  }
}

function seatPositions(match: MatchSnapshot): Map<number, string> {
  const positions = new Map<number, string>();
  const local = match.CurrentPlayerIdx;
  const layoutOrder = match.NumPlayers === 2 ? ["bottom", "top"] : ["bottom", "right", "top", "left"];
  for (const player of match.Players) {
    const offset = (player.ID - local + match.NumPlayers) % match.NumPlayers;
    positions.set(player.ID, layoutOrder[offset] || "top");
  }
  return positions;
}

function readLocale(raw: string | null): LocaleCode {
  if (raw === "en-US" || raw === "pt-BR") {
    return raw;
  }
  // First visit (no stored preference): follow the browser language so
  // players from outside Brazil get English UI and CPU chat right away.
  const browserLang = (navigator.language || "").toLowerCase();
  return browserLang.startsWith("pt") ? "pt-BR" : "en-US";
}

function requireBundle(): SnapshotBundle {
  if (!state.bundle) {
    throw new Error("bundle unavailable");
  }
  return state.bundle;
}

function t(key: string, ...args: Array<string | number>): string {
  return translate(state.locale, key, ...args);
}

function errorMessage(value: unknown): string {
  if (value instanceof Error) {
    return value.message;
  }
  return String(value || "unknown error");
}

function escapeHtml(value: string): string {
  return value
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}

function extractAgentParamsFromLocation(): {
  agentMode: boolean;
  autojoin: boolean;
  autostart: "" | "offline";
  name: string;
  role: "auto" | "partner" | "opponent";
  players: 2 | 4;
  variant: GameVariant | "";
} {
  const params = new URLSearchParams(window.location.search);
  const roleRaw = (params.get("role") || "").trim();
  const role = roleRaw === "partner" || roleRaw === "opponent" ? roleRaw : "auto";
  const players = params.get("players") === "4" ? 4 : 2;
  const autostart = params.get("autostart") === "offline" ? "offline" : "";
  return {
    agentMode: params.get("agent") === "1" || params.get("autojoin") === "1" || autostart === "offline",
    autojoin: params.get("autojoin") === "1",
    autostart,
    name: (params.get("name") || "").trim(),
    role,
    players,
    variant: params.get("variant") === "mineiro" ? "mineiro" : params.get("variant") === "paulista" ? "paulista" : "",
  };
}

function buildAgentShareUrl(opts: {
  mode: "online" | "solo";
  inviteKey?: string;
  agentName: string;
  role: string;
  players?: 2 | 4;
  variant?: GameVariant;
}): string {
  const url = new URL(window.location.href);
  url.search = "";
  url.hash = "";
  url.searchParams.set("agent", "1");
  const cleanName = (opts.agentName || "LLM-Agent").trim() || "LLM-Agent";
  url.searchParams.set("name", cleanName);
  if (opts.mode === "online" && opts.inviteKey) {
    url.searchParams.set("autojoin", "1");
    url.searchParams.set("convite", opts.inviteKey);
    url.searchParams.set("role", opts.role || "opponent");
  } else {
    url.searchParams.set("autostart", "offline");
    url.searchParams.set("players", String(opts.players === 4 ? 4 : 2));
    url.searchParams.set("variant", opts.variant || state.variant);
  }
  return url.toString();
}

function buildAgentPrompt(opts: {
  mode: "online" | "solo";
  inviteKey?: string;
  agentName: string;
  role: "auto" | "partner" | "opponent";
  players?: 2 | 4;
  variant?: GameVariant;
}): string {
  const cleanName = (opts.agentName || "LLM-Agent").trim() || "LLM-Agent";
  const variant = opts.variant || screenVariant();
  const mineiro = isMineiro(variant);
  const variantName = mineiro ? "Truco Mineiro" : "Truco Paulista";
  const agentUrl = buildAgentShareUrl({ ...opts, variant });
  const origin = window.location.origin;

  if (state.locale === "en-US") {
    const modeLine = opts.mode === "online" && opts.inviteKey
      ? `Online table invite key: ${opts.inviteKey} (role: ${opts.role})`
      : `Solo match vs CPU (${opts.players === 4 ? "4 players / teams" : "2 players / 1v1"})`;
    const httpJoinStep = opts.mode === "online" && opts.inviteKey
      ? `2. Join table: POST ${origin}/api/joinOnline with header X-Session-ID and body {"key":"${opts.inviteKey}","name":"${cleanName}","role":"${opts.role}"}`
      : `2. Start match: POST ${origin}/api/startGame with header X-Session-ID and body {"name":"${cleanName}","numPlayers":${opts.players === 4 ? 4 : 2},"variant":"${variant}"}`;

    return [
      `You are playing ${variantName} as "${cleanName}".`,
      modeLine,
      "",
      `Direct Agent Link (auto-connects):`,
      agentUrl,
      "",
      "HOW TO PLAY (choose Option A if you control a browser, or Option B if you call HTTP):",
      "",
      "Option A — Browser / Computer-Use:",
      "1. Open the Direct Agent Link above (you will join/start automatically).",
      '2. Read structured game state from <script id="truco-agent-state" type="application/json"> or window.__TRUCO_AGENT__.getState().',
      "3. Act only when actions.can_play_card or actions.must_respond is true, by calling window.__TRUCO_AGENT__ (.play(idx, faceDown), .truco(), .accept(), .refuse(), .sendChat(msg)) or clicking [data-agent-action] buttons.",
      "",
      "Option B — Direct HTTP API:",
      `1. POST ${origin}/api/createSession -> read sessionId.`,
      httpJoinStep,
      `3. Poll state: POST ${origin}/api/pollEvents (X-Session-ID). Read bundle.match and bundle.ui.actions.`,
      `4. Play card: POST ${origin}/api/play {"cardIndex":0,"faceDown":false} (faceDown only valid from trick 2+, never in Iron Hand).`,
      `5. Truco / respond: POST ${origin}/api/truco | /api/accept | /api/refuse.`,
      `6. Table chat (optional, short, no links): POST ${origin}/api/sendChat {"message":"..."}.`,
      "",
      `${variantName.toUpperCase()} RULES:`,
      "- Goal: first team to 12 points wins. Best of 3 tricks per hand.",
      ...(mineiro
        ? [
            "- No vira. Fixed manilhas: 4 of Clubs (zap) > 7 of Hearts (copas) > Ace of Spades (espadilha) > 7 of Diamonds (pica-fumo).",
            "- Hand starts worth 2. Raise ladder: truco 4 -> seis 6 -> dez 10 -> doze 12.",
            "- At 10 points (Hand of 10): play for 4 or run (opponents +2); no truco calls. At 10x10 (Iron Hand), cards are hidden and the hand is worth 2.",
          ]
        : [
            "- Manilha (trump) rank = next rank after Vira in cycle: 4 -> 5 -> 6 -> 7 -> Q -> J -> K -> A -> 2 -> 3 -> 4.",
            "- Manilha suits: Clubs (Paus/Zap) > Hearts (Copas) > Spades (Espadas) > Diamonds (Ouros).",
            "- Hand starts worth 1. Raise ladder: truco 3 -> seis 6 -> nove 9 -> doze 12.",
            "- At 11 points (Hand of 11), calling Truco causes instant defeat. At 11x11 (Iron Hand), cards are hidden.",
          ]),
      "- Regular card order: 3 > 2 > A > K > J > Q > 7 > 6 > 5 > 4.",
      "- Never reveal your own cards in chat. Play strategically and decisively until MatchFinished is true.",
    ].join("\n");
  }

  const modeLine = opts.mode === "online" && opts.inviteKey
    ? `Mesa online · Convite: ${opts.inviteKey} (papel: ${opts.role})`
    : `Partida solo contra CPU (${opts.players === 4 ? "4 jogadores / duplas" : "2 jogadores / 1x1"})`;
  const httpJoinStep = opts.mode === "online" && opts.inviteKey
    ? `2. Entrar na mesa: POST ${origin}/api/joinOnline com header X-Session-ID e JSON {"key":"${opts.inviteKey}","name":"${cleanName}","role":"${opts.role}"}`
    : `2. Iniciar partida: POST ${origin}/api/startGame com header X-Session-ID e JSON {"name":"${cleanName}","numPlayers":${opts.players === 4 ? 4 : 2},"variant":"${variant}"}`;

  return [
    `Você vai jogar ${variantName} como "${cleanName}".`,
    modeLine,
    "",
    "Link Direto do Agente (entra automaticamente):",
    agentUrl,
    "",
    "COMO JOGAR (use a Opção A se estiver controlando um navegador, ou a Opção B via HTTP API):",
    "",
    "Opção A — Browser / Computer-Use:",
    "1. Abra o Link Direto do Agente acima (a entrada/início acontece automaticamente).",
    '2. Leia o estado estruturado em <script id="truco-agent-state" type="application/json"> ou window.__TRUCO_AGENT__.getState().',
    "3. Só aja quando actions.can_play_card ou actions.must_respond for true, usando window.__TRUCO_AGENT__ (.play(idx, faceDown), .truco(), .accept(), .refuse(), .sendChat(msg)) ou clicando nos botões [data-agent-action].",
    "",
    "Opção B — HTTP API Direta:",
    `1. POST ${origin}/api/createSession -> guarde sessionId.`,
    httpJoinStep,
    `3. Sincronize o estado: POST ${origin}/api/pollEvents (header X-Session-ID). Leia bundle.match e bundle.ui.actions.`,
    `4. Jogar carta: POST ${origin}/api/play {"cardIndex":0,"faceDown":false} (carta virada só a partir da 2ª vaza e nunca na Mão de Ferro).`,
    `5. Apostas: POST ${origin}/api/truco | /api/accept | /api/refuse.`,
    `6. Chat da mesa (opcional, curto e sem links): POST ${origin}/api/sendChat {"message":"..."}.`,
    "",
    `REGRAS DO ${variantName.toUpperCase()}:`,
    "- Vence quem fizer 12 tentos primeiro; cada mão é melhor de 3 vazas.",
    ...(mineiro
      ? [
          "- Sem vira. Manilhas fixas: 4 de Paus (zap) > 7 de Copas > A de Espadas (espadilha) > 7 de Ouros (pica-fumo).",
          "- A mão começa valendo 2. Escada de pedidos: truco 4 -> seis 6 -> dez 10 -> doze 12.",
          "- Na Mão de 10: jogar valendo 4 ou correr (adversário +2); sem pedidos de truco. Na Mão de Ferro (10x10), cartas ocultas e mão valendo 2.",
        ]
      : [
          "- Manilha = carta seguinte ao Vira no ciclo: 4 -> 5 -> 6 -> 7 -> Q -> J -> K -> A -> 2 -> 3 -> 4.",
          "- Naipes da manilha: ♣ Paus (Zap) > ♥ Copas > ♠ Espadas > ♦ Ouros.",
          "- A mão começa valendo 1. Escada de pedidos: truco 3 -> seis 6 -> nove 9 -> doze 12.",
          "- Na Mão de 11, pedir Truco causa derrota imediata. Na Mão de Ferro (11x11), as cartas ficam ocultas.",
        ]),
    "- Ordem das cartas comuns: 3 > 2 > A > K > J > Q > 7 > 6 > 5 > 4.",
    "- Nunca revele suas cartas no chat. Jogue até MatchFinished === true.",
  ].join("\n");
}

function renderAgentSetupCard(defaultName: string): string {
  const isSolo = state.agentTab === "solo";
  const soloUrl = buildAgentShareUrl({
    mode: "solo",
    agentName: state.agentName,
    role: state.agentRole,
    players: state.agentSoloPlayers,
  });
  const soloPrompt = buildAgentPrompt({
    mode: "solo",
    agentName: state.agentName,
    role: state.agentRole,
    players: state.agentSoloPlayers,
  });

  return `
    <article id="agent-setup-card" class="surface-card form-card agent-form-card">
      <div class="card-head">
        <div>
          <span class="section-pill section-pill-agent">${escapeHtml(t("setup_mode_agent"))}</span>
          <h2><span aria-hidden="true">🤖 </span>${escapeHtml(t("setup_agent_title"))}</h2>
          <p>${escapeHtml(t("setup_agent_note"))}</p>
        </div>
        <strong class="form-emphasis">${escapeHtml(t("setup_agent_caption"))}</strong>
      </div>

      <div class="online-tabs" role="tablist" aria-label="${escapeHtml(t("setup_agent_title"))}">
        <button type="button" id="agent-tab-online" role="tab" aria-selected="${!isSolo ? "true" : "false"}" aria-controls="agent-tabpanel" tabindex="${!isSolo ? "0" : "-1"}" class="online-tab-btn${!isSolo ? " is-active" : ""}" data-agent-tab="online">
          ${escapeHtml(t("agent_tab_online"))}
        </button>
        <button type="button" id="agent-tab-solo" role="tab" aria-selected="${isSolo ? "true" : "false"}" aria-controls="agent-tabpanel" tabindex="${isSolo ? "0" : "-1"}" class="online-tab-btn${isSolo ? " is-active" : ""}" data-agent-tab="solo">
          ${escapeHtml(t("agent_tab_solo"))}
        </button>
      </div>

      <div id="agent-tabpanel" role="tabpanel" aria-labelledby="agent-tab-${isSolo ? "solo" : "online"}">
      <div class="agent-config-grid">
        <label>
          <span>${escapeHtml(t("agent_name_label"))}</span>
          <input type="text" maxlength="24" value="${escapeHtml(state.agentName)}" placeholder="${escapeHtml(t("agent_name_placeholder"))}" data-agent-name="true" autocomplete="off">
        </label>
        ${!isSolo ? `
          <label>
            <span>${escapeHtml(t("agent_role_label"))}</span>
            <select data-agent-role="true">
              <option value="opponent"${state.agentRole === "opponent" ? " selected" : ""}>${escapeHtml(t("role_opponent"))}</option>
              <option value="partner"${state.agentRole === "partner" ? " selected" : ""}>${escapeHtml(t("role_partner"))}</option>
              <option value="auto"${state.agentRole === "auto" ? " selected" : ""}>${escapeHtml(t("role_auto"))}</option>
            </select>
          </label>
        ` : ""}
      </div>

      ${!isSolo ? `
        <form class="mode-form mode-form-clean" data-api-action="startOnlineHost" data-form-id="startAgentHost">
          <input type="hidden" name="name" value="${escapeHtml(defaultName)}" data-sync-player-name="true">
          <input type="hidden" name="variant" value="${state.variant}">
          <input type="hidden" name="relay_url" value="${escapeHtml(state.relayURL)}">
          ${renderPlayerCountToggle("online", state.onlinePlayers)}
          <button class="primary-button setup-cta" type="submit"${busyAttr("startAgentHost")}>
            <span aria-hidden="true">🤖 </span>${buttonLabel("startAgentHost", t("agent_create_host_btn"))}
          </button>
        </form>
      ` : `
        <div class="agent-solo-box">
          ${renderPlayerCountToggle("agent-solo", state.agentSoloPlayers)}
          <div class="invite-share-actions">
            <button type="button" class="secondary-button strong" data-agent-copy-link="true" data-copy-text="${escapeHtml(soloUrl)}" data-copy-done="${escapeHtml(t("agent_link_copied"))}">
              ${escapeHtml(t("agent_copy_link"))}
            </button>
            <button type="button" class="primary-button" data-agent-copy-prompt="true" data-copy-text="${escapeHtml(soloPrompt)}" data-copy-done="${escapeHtml(t("agent_prompt_copied"))}">
              ${escapeHtml(t("agent_copy_prompt"))}
            </button>
          </div>
          <code class="invite-code" data-agent-share-link="true" data-copy-text="${escapeHtml(soloUrl)}" data-copy-done="${escapeHtml(t("agent_link_copied"))}" role="button" tabindex="0" aria-label="${escapeHtml(t("a11y_copy_value", t("agent_copy_link")))}">${escapeHtml(soloUrl)}</code>
          <label class="agent-prompt-field">
            <span>${escapeHtml(t("agent_prompt_label"))}</span>
            <textarea class="agent-prompt-textarea" rows="6" readonly data-agent-prompt-preview="true">${escapeHtml(soloPrompt)}</textarea>
          </label>
        </div>
      `}
      </div>
    </article>
  `;
}

function renderAgentInvitePanel(inviteKey: string): string {
  const agentUrl = buildAgentShareUrl({
    mode: "online",
    inviteKey,
    agentName: state.agentName,
    role: state.agentRole,
  });
  const promptText = buildAgentPrompt({
    mode: "online",
    inviteKey,
    agentName: state.agentName,
    role: state.agentRole,
  });
  return `
    <details class="agent-invite-panel" data-details-key="agent-invite" data-agent-invite-key="${escapeHtml(inviteKey)}"${state.openAgentPanel ? " open" : ""}>
      <summary class="agent-invite-summary"><span aria-hidden="true">🤖 </span>${escapeHtml(t("agent_panel_title"))}</summary>
      <div class="agent-invite-body">
        <p class="supporting-copy">${escapeHtml(t("agent_panel_hint"))}</p>
        <div class="agent-config-grid">
          <label>
            <span>${escapeHtml(t("agent_name_label"))}</span>
            <input type="text" maxlength="24" value="${escapeHtml(state.agentName)}" placeholder="${escapeHtml(t("agent_name_placeholder"))}" data-agent-name="true" autocomplete="off">
          </label>
          <label>
            <span>${escapeHtml(t("agent_role_label"))}</span>
            <select data-agent-role="true">
              <option value="opponent"${state.agentRole === "opponent" ? " selected" : ""}>${escapeHtml(t("role_opponent"))}</option>
              <option value="partner"${state.agentRole === "partner" ? " selected" : ""}>${escapeHtml(t("role_partner"))}</option>
              <option value="auto"${state.agentRole === "auto" ? " selected" : ""}>${escapeHtml(t("role_auto"))}</option>
            </select>
          </label>
        </div>
        <div class="invite-share-actions">
          <button type="button" class="secondary-button strong" data-agent-copy-link="true" data-copy-text="${escapeHtml(agentUrl)}" data-copy-done="${escapeHtml(t("agent_link_copied"))}">
            ${escapeHtml(t("agent_copy_link"))}
          </button>
          <button type="button" class="primary-button" data-agent-copy-prompt="true" data-copy-text="${escapeHtml(promptText)}" data-copy-done="${escapeHtml(t("agent_prompt_copied"))}">
            ${escapeHtml(t("agent_copy_prompt"))}
          </button>
        </div>
        <code class="invite-code" data-agent-share-link="true" data-copy-text="${escapeHtml(agentUrl)}" data-copy-done="${escapeHtml(t("agent_link_copied"))}" role="button" tabindex="0" aria-label="${escapeHtml(t("a11y_copy_value", t("agent_copy_link")))}">${escapeHtml(agentUrl)}</code>
        <label class="agent-prompt-field">
          <span>${escapeHtml(t("agent_prompt_label"))}</span>
          <textarea class="agent-prompt-textarea" rows="7" readonly data-agent-prompt-preview="true">${escapeHtml(promptText)}</textarea>
        </label>
      </div>
    </details>
  `;
}

function syncAgentOutputs(): void {
  const lobbyInvite = state.bundle?.lobby?.invite_key || "";
  const panel = root.querySelector<HTMLElement>("[data-agent-invite-key]");
  const inviteKey = panel?.dataset.agentInviteKey || lobbyInvite;
  const mode: "online" | "solo" = inviteKey ? "online" : "solo";
  const agentUrl = buildAgentShareUrl({
    mode,
    inviteKey: inviteKey || undefined,
    agentName: state.agentName,
    role: state.agentRole,
    players: state.agentSoloPlayers,
  });
  const promptText = buildAgentPrompt({
    mode,
    inviteKey: inviteKey || undefined,
    agentName: state.agentName,
    role: state.agentRole,
    players: state.agentSoloPlayers,
  });

  for (const el of root.querySelectorAll<HTMLElement>("[data-agent-share-link]")) {
    el.textContent = agentUrl;
    el.dataset.copyText = agentUrl;
  }
  for (const btn of root.querySelectorAll<HTMLElement>("[data-agent-copy-link]")) {
    btn.dataset.copyText = agentUrl;
  }
  for (const btn of root.querySelectorAll<HTMLElement>("[data-agent-copy-prompt]")) {
    btn.dataset.copyText = promptText;
  }
  for (const ta of root.querySelectorAll<HTMLTextAreaElement>("[data-agent-prompt-preview]")) {
    ta.value = promptText;
  }
}

function buildAgentStateSnapshot(): Record<string, unknown> {
  const match = state.bundle?.match;
  const actions = state.bundle?.ui?.actions;
  const localPlayer = match?.Players.find((p) => p.ID === match.CurrentPlayerIdx);
  return {
    sessionId: state.sessionId,
    mode: state.bundle?.mode || "idle",
    variant: bundleVariant(state.bundle),
    view: currentView(),
    queue: state.queue,
    agentMode: state.agentMode,
    busy: state.busyForm !== "",
    error: state.error,
    actions: actions || null,
    match: match ? {
      numPlayers: match.NumPlayers,
      localPlayerIdx: match.CurrentPlayerIdx,
      turnPlayer: match.TurnPlayer,
      hand: (localPlayer?.Hand || []).map((c, idx) => ({ index: idx, rank: c.Rank, suit: c.Suit })),
      variant: matchVariant(match),
      vira: match.CurrentHand.Vira,
      manilha: match.CurrentHand.Manilha,
      fixedManilhas: isMineiro(matchVariant(match))
        ? MINEIRO_MANILHAS.map((card) => ({ rank: card.Rank, suit: card.Suit, nickname: card.nickname }))
        : null,
      round: match.CurrentHand.Round,
      stake: match.CurrentHand.Stake,
      trickResults: match.CurrentHand.TrickResults,
      roundCards: match.CurrentHand.RoundCards,
      pendingRaiseFor: match.PendingRaiseFor,
      pendingRaiseTo: match.PendingRaiseTo,
      isMaoDeOnze: match.CurrentHand.IsMaoDeOnze,
      maoDeOnzePending: match.CurrentHand.MaoDeOnzePending,
      maoDeOnzeTeam: match.CurrentHand.MaoDeOnzeTeam,
      isMaoDeFerro: match.CurrentHand.IsMaoDeFerro,
      matchPoints: match.MatchPoints,
      matchFinished: match.MatchFinished,
      winnerTeam: match.WinnerTeam,
      recentLogs: match.Logs.slice(-6),
    } : null,
  };
}

function updateAgentStateScript(): void {
  let scriptEl = document.getElementById("truco-agent-state") as HTMLScriptElement | null;
  if (!state.agentMode) {
    if (scriptEl) {
      scriptEl.remove();
    }
    return;
  }
  if (!scriptEl) {
    scriptEl = document.createElement("script");
    scriptEl.id = "truco-agent-state";
    scriptEl.type = "application/json";
    root.appendChild(scriptEl);
  }
  scriptEl.textContent = JSON.stringify(buildAgentStateSnapshot());
}

function installAgentWindowBridge(): void {
  const runAgentAction = async (action: string, payload?: Record<string, unknown>): Promise<Record<string, unknown>> => {
    flushPendingVisualHold();
    if (isOnlineOnlyAction(action)) {
      await ensureOnlineSession();
    } else {
      await ensureSession();
    }
    const res = await sendRequest(action, payload);
    if (!res.ok) {
      if (res.bundle) {
        updateStateFromResult(res);
      }
      render();
      throw new Error(res.error || action);
    }
    updateStateFromResult(res);
    await syncAfterAction(action);
    render();
    return buildAgentStateSnapshot();
  };

  (window as unknown as Record<string, unknown>).__TRUCO_AGENT__ = {
    getState: () => buildAgentStateSnapshot(),
    play: (cardIndex: number, faceDown = false) => runAgentAction("play", { cardIndex, faceDown }),
    truco: () => runAgentAction("truco"),
    accept: () => runAgentAction("accept"),
    refuse: () => runAgentAction("refuse"),
    sendChat: (message: string) => runAgentAction("sendChat", { message }),
    newHand: () => runAgentAction("newHand"),
    reset: () => runAgentAction("reset"),
    joinPublicQueue: (payload?: Record<string, unknown>) =>
      runAgentAction("joinPublicQueue", { name: state.playerName || state.agentName, variant: state.variant, numPlayers: state.publicPlayers, ...payload }),
    publicQueueStatus: () => runAgentAction("publicQueueStatus"),
    leavePublicQueue: () => runAgentAction("leavePublicQueue"),
    pollEvents: async () => {
      await syncSnapshot({ withEvents: true });
      render();
      return buildAgentStateSnapshot();
    },
  };
}
