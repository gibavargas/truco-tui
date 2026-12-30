import { layout, prepare } from "@chenglou/pretext";
import { translate } from "./i18n";
import { renderGameScreen } from "./ui/game-screen";
import { renderLobbyScreen } from "./ui/lobby-screen";
import { renderSetupScreen } from "./ui/setup-screen";
import {
  expectedModesForAction,
  recoveryStateForBundle,
  shouldApplyIncomingSequence,
  viewForMode,
} from "./runtime-state";
import type { ViewName } from "./runtime-state";
import type { GamePanelTab } from "./ui/game-screen";
import type { LobbyPanelTab } from "./ui/lobby-screen";
import type {
  Card,
  LocaleCode,
  LobbySlotState,
  MatchSnapshot,
  RuntimeEvent,
  RuntimeUpdate,
  SnapshotBundle,
} from "./types";
import {
  activeTransportLabel,
  connectionPathLabel,
  fallbackReasonLabel,
  requestedTransportLabel,
  seatProtocolLabel,
} from "./ui/network-copy";
import { copyText, invoke, onRuntimeUpdate, snapshot } from "./wails";

type ClientAction = "refresh" | "toggle-diagnostics";
type MutationExpectation = { modes: string[]; timeoutLabel: string };
type RefreshState = "idle" | "ok" | "error" | "stale";

interface AppState {
  locale: LocaleCode;
  bundle: SnapshotBundle | null;
  events: RuntimeEvent[];
  playerName: string;
  relayURL: string;
  transportMode: string;
  error: string;
  busyForm: string;
  initialized: boolean;
  diagnosticsOpen: boolean;
  lobbyPanelTab: LobbyPanelTab;
  gamePanelTab: GamePanelTab;
  pendingAction: string;
  lastSubmittedAction: string;
  lastExpectedModes: string[];
  lastSeenSequence: number;
  lastMode: string;
  lastRefreshState: RefreshState;
  lastRefreshError: string;
  lastRenderError: string;
}

const LOCALE_KEY = "truco-wails-locale";
const PLAYER_KEY = "truco-wails-player-name";
const RELAY_KEY = "truco-wails-relay-url";
const TRANSPORT_KEY = "truco-wails-transport-mode";
const EVENT_LIMIT = 80;
const ACTION_TIMEOUT_MS = 15000;
const SNAPSHOT_TIMEOUT_MS = 4000;
let localeSeq = 0;
const rootElement = document.querySelector<HTMLElement>("#app");

if (!rootElement) {
  throw new Error("missing #app root");
}

const root = rootElement;
const preparedCache = new Map<string, ReturnType<typeof prepare>>();
let resizeTimer = 0;

const state: AppState = {
  locale: readLocale(localStorage.getItem(LOCALE_KEY)),
  bundle: null,
  events: [],
  playerName: localStorage.getItem(PLAYER_KEY) || "",
  relayURL: localStorage.getItem(RELAY_KEY) || "",
  transportMode: localStorage.getItem(TRANSPORT_KEY) || "",
  error: "",
  busyForm: "",
  initialized: false,
  diagnosticsOpen: false,
  lobbyPanelTab: "pulse",
  gamePanelTab: "pulse",
  pendingAction: "",
  lastSubmittedAction: "",
  lastExpectedModes: [],
  lastSeenSequence: 0,
  lastMode: "idle",
  lastRefreshState: "idle",
  lastRefreshError: "",
  lastRenderError: "",
};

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

  const copyButton = target.closest<HTMLElement>("[data-copy-text]");
  if (copyButton) {
    void copyInvite(copyButton);
    return;
  }

  const clientAction = target.closest<HTMLElement>("[data-client-action]");
  if (clientAction) {
    event.preventDefault();
    void runClientAction(clientAction.dataset.clientAction as ClientAction | undefined);
    return;
  }

  const panelTab = target.closest<HTMLElement>("[data-panel-tab]");
  if (panelTab) {
    event.preventDefault();
    setPanelTab(panelTab.dataset.panelTab || "");
  }
});

root.addEventListener("keydown", (event) => {
  handlePanelTabKeydown(event);
});

window.addEventListener("keydown", (event) => {
  if (event.defaultPrevented || event.ctrlKey || event.metaKey || event.altKey || state.busyForm) {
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
    const pendingTo = state.bundle.match.PendingRaiseTo || nextStake(state.bundle.match.CurrentHand.Stake);
    if (key === "a" && actions.can_accept) {
      formId = "accept";
    } else if ((key === "t" || key === "s") && actions.can_ask_or_raise && !state.bundle.match.CurrentHand.MaoDeOnzePending && pendingTo < 12) {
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

root.addEventListener("change", (event) => {
  const select = event.target as HTMLSelectElement | null;
  if (!select || select.name !== "locale") {
    return;
  }
  void applyLocale(readLocale(select.value));
});

window.addEventListener("resize", () => {
  window.clearTimeout(resizeTimer);
  resizeTimer = window.setTimeout(() => syncMeasuredBlocks(), 90);
});

async function bootstrap(): Promise<void> {
  render();
  try {
    await onRuntimeUpdate((update) => {
      applyRuntimeUpdate(update);
      if (!update.bundle.connection.last_error) {
        state.error = "";
      }
      render();
    });
    await refreshSnapshot();
    state.initialized = true;
    state.error = "";
  } catch (error) {
    state.error = errorMessage(error);
  }
  render();
}

async function refreshSnapshot(): Promise<void> {
  const bundle = await snapshot();
  state.lastRenderError = "";
  applyBundle(bundle, "snapshot");
}

function applyRuntimeUpdate(update: RuntimeUpdate): void {
  state.lastRenderError = "";
  if (!applyBundle(update.bundle, "event")) {
    return;
  }

  if (update.events && update.events.length > 0) {
    state.events = [...state.events, ...update.events].slice(-EVENT_LIMIT);
  }
}

async function applyLocale(locale: LocaleCode): Promise<void> {
  const mySeq = ++localeSeq;
  state.locale = locale;
  localStorage.setItem(LOCALE_KEY, locale);
  document.documentElement.lang = locale === "en-US" ? "en" : "pt-BR";
  render();

  try {
    const result = await invoke("setLocale", { locale });
    if (mySeq !== localeSeq) {
      return;
    }
    if (result?.message) {
      await refreshSnapshot();
      throw new Error(result.code ? `${result.code}: ${result.message}` : result.message);
    }
    state.error = "";
  } catch (error) {
    if (mySeq === localeSeq) {
      state.error = errorMessage(error);
    }
  }

  if (mySeq === localeSeq) {
    render();
  }
}

async function submitForm(form: HTMLFormElement): Promise<void> {
  const action = form.dataset.apiAction;
  if (!action || state.busyForm) {
    return;
  }

  const payload = formPayload(form);
  const formId = form.dataset.formId || action;
  const expectation = mutationExpectation(action);
  state.busyForm = formId;
  state.pendingAction = action;
  state.lastSubmittedAction = action;
  state.lastExpectedModes = expectation.modes;
  state.lastRenderError = "";
  state.lastRefreshState = "idle";
  state.lastRefreshError = "";
  state.error = "";
  render();

  try {
    persistInputs(payload);
    const result = await withTimeout(
      invoke(action, payload),
      ACTION_TIMEOUT_MS,
      t("status_action_timeout", expectation.timeoutLabel),
    );
    if (result?.message) {
      await reconcileSnapshot(action, expectation, true);
      throw new Error(result.code ? `${result.code}: ${result.message}` : result.message);
    }
    if (action === "closeSession" || action === "reset" || action === "startGame" || action === "startOnlineHost" || action === "joinOnline") {
      state.events = [];
    }
    await reconcileSnapshot(action, expectation, false);
    state.error = "";
  } catch (error) {
    state.error = errorMessage(error);
  } finally {
    state.busyForm = "";
    state.pendingAction = "";
    render();
  }
}

async function runClientAction(action: ClientAction | undefined): Promise<void> {
  if (!action) {
    return;
  }
  switch (action) {
    case "refresh":
      try {
        await refreshSnapshot();
        state.error = "";
      } catch (error) {
        state.error = errorMessage(error);
      }
      render();
      return;
    case "toggle-diagnostics":
      state.diagnosticsOpen = !state.diagnosticsOpen;
      render();
      return;
    default:
      return;
  }
}

function setPanelTab(raw: string): void {
  const [surface, value] = raw.split(":");
  if (surface === "lobby" && (value === "pulse" || value === "network" || value === "chat")) {
    state.lobbyPanelTab = value;
    render();
    return;
  }
  if (surface === "game" && (value === "pulse" || value === "network" || value === "chat")) {
    state.gamePanelTab = value;
    render();
  }
}

function currentView(): ViewName {
  return viewForMode(state.bundle?.mode || "idle");
}

function isOnlineMode(): boolean {
  const mode = state.bundle?.mode || "";
  return mode.startsWith("host_") || mode.startsWith("client_");
}

function render(): void {
  const focusState = captureFocusState();
  root.innerHTML = renderApp();
  restoreFocusState(focusState);
  syncMeasuredBlocks();
}

interface FocusState {
  selector: string;
  focusKey: string;
  value?: string;
  selectionStart: number | null;
  selectionEnd: number | null;
}

function captureFocusState(): FocusState | null {
  const active = document.activeElement;
  if (!(active instanceof HTMLElement) || !root.contains(active)) {
    return null;
  }
  const key = active.getAttribute("data-focus-key") || active.id || ("name" in active ? active.getAttribute("name") : "");
  if (!key) {
    return null;
  }
  const formId = active.closest("form")?.getAttribute("data-form-id");
  const selector = active.getAttribute("data-focus-key")
    ? `[data-focus-key="${CSS.escape(active.getAttribute("data-focus-key") || "")}"]`
    : formId && active.getAttribute("name")
      ? `form[data-form-id="${CSS.escape(formId)}"] [name="${CSS.escape(active.getAttribute("name") || "")}"]`
      : active.id
        ? `#${CSS.escape(active.id)}`
        : "";
  if (!selector) {
    return null;
  }
  const isTextControl = active instanceof HTMLInputElement || active instanceof HTMLTextAreaElement || active instanceof HTMLSelectElement;
  return {
    selector,
    focusKey: key,
    value: isTextControl ? active.value : undefined,
    selectionStart: active instanceof HTMLInputElement || active instanceof HTMLTextAreaElement ? active.selectionStart : null,
    selectionEnd: active instanceof HTMLInputElement || active instanceof HTMLTextAreaElement ? active.selectionEnd : null,
  };
}

function restoreFocusState(stateToRestore: FocusState | null): void {
  if (!stateToRestore) {
    return;
  }
  const next = root.querySelector<HTMLElement>(stateToRestore.selector);
  if (!next) {
    return;
  }
  if (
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
    next.setSelectionRange(stateToRestore.selectionStart, stateToRestore.selectionEnd);
  }
}

function handlePanelTabKeydown(event: KeyboardEvent): void {
  const tab = (event.target as HTMLElement | null)?.closest<HTMLButtonElement>("[data-panel-tab][role=\"tab\"]");
  if (!tab) {
    return;
  }
  const list = tab.closest<HTMLElement>("[role=\"tablist\"]");
  if (!list) {
    return;
  }
  const tabs = Array.from(list.querySelectorAll<HTMLButtonElement>("[data-panel-tab][role=\"tab\"]"));
  if (tabs.length < 2) {
    return;
  }
  const currentIndex = tabs.indexOf(tab);
  if (currentIndex < 0) {
    return;
  }

  let nextIndex = currentIndex;
  switch (event.key) {
    case "ArrowRight":
    case "ArrowDown":
      nextIndex = (currentIndex + 1) % tabs.length;
      break;
    case "ArrowLeft":
    case "ArrowUp":
      nextIndex = (currentIndex - 1 + tabs.length) % tabs.length;
      break;
    case "Home":
      nextIndex = 0;
      break;
    case "End":
      nextIndex = tabs.length - 1;
      break;
    default:
      return;
  }

  event.preventDefault();
  activatePanelTab(tabs[nextIndex]);
}

function activatePanelTab(tab: HTMLButtonElement): void {
  const panelTab = tab.dataset.panelTab;
  const focusKey = tab.dataset.focusKey;
  if (!panelTab) {
    return;
  }
  setPanelTab(panelTab);
  if (!focusKey) {
    return;
  }
  window.requestAnimationFrame(() => {
    root.querySelector<HTMLElement>(`[data-focus-key="${CSS.escape(focusKey)}"]`)?.focus({ preventScroll: true });
  });
}

function renderApp(): string {
  return `
    <div class="page-shell">
      <div class="page-aura page-aura-left"></div>
      <div class="page-aura page-aura-right"></div>
      <main class="app-shell" aria-busy="${state.busyForm ? "true" : "false"}">
        <header class="hero-card">
          <div class="hero-copy">
            <p class="eyebrow">${escapeHtml(t("app_kicker"))}</p>
            <div class="hero-title-row">
              <h1>${escapeHtml(t("title_main"))}</h1>
              <span class="hero-stamp">${escapeHtml(t("app_stamp"))}</span>
            </div>
            <p class="hero-subtitle" data-pretext-block="lock-height">${escapeHtml(t("title_sub"))}</p>
          </div>
          <div class="hero-tools">
            <form class="locale-card">
              <label for="locale-select">${escapeHtml(t("locale_label"))}</label>
              <select id="locale-select" name="locale">
                ${localeOptions(state.locale)}
              </select>
            </form>
            <div class="desktop-action-row">
              <button class="ghost-button" type="button" data-client-action="refresh" data-focus-key="client:refresh">${escapeHtml(t("header_resync"))}</button>
              <button class="ghost-button strong" type="button" data-client-action="toggle-diagnostics" data-focus-key="client:toggle-diagnostics" aria-controls="diagnostics-panel" aria-expanded="${state.diagnosticsOpen ? "true" : "false"}" aria-pressed="${state.diagnosticsOpen ? "true" : "false"}">
                ${escapeHtml(state.diagnosticsOpen ? t("header_hide_diagnostics") : t("header_diagnostics"))}
              </button>
            </div>
          </div>
        </header>
        ${renderRuntimeBanner()}
        ${renderSafeView()}
        ${renderDiagnostics()}
      </main>
    </div>
  `;
}

function renderRuntimeBanner(): string {
  const classes = ["runtime-banner"];
  let message = "";
  const eventSignal = recentEventSignal();

  if (state.pendingAction) {
    classes.push("runtime-banner-info");
    message = t("status_action_pending", describeAction(state.pendingAction));
  } else if (state.lastRenderError) {
    classes.push("runtime-banner-warning");
    message = `${t("status_render_recovery")} ${state.lastRenderError}`;
  } else if (state.error) {
    classes.push("runtime-banner-danger");
    message = state.error;
  } else if (runtimeLastError()) {
    classes.push("runtime-banner-danger");
    message = runtimeLastError() || "";
  } else if (state.lastRefreshState === "stale") {
    classes.push("runtime-banner-warning");
    message = t("status_refresh_stale", formatExpectedModes(state.lastExpectedModes));
  } else if (state.lastRefreshState === "error" && state.lastRefreshError) {
    classes.push("runtime-banner-warning");
    message = state.lastRefreshError;
  } else if (eventSignal) {
    classes.push("runtime-banner-info");
    message = eventSignal;
  }

  if (!message) {
    return "";
  }

  return `
    <section class="${classes.join(" ")}" role="${state.lastRenderError || state.lastRefreshState === "error" ? "alert" : "status"}" aria-live="${state.lastRenderError || state.lastRefreshState === "error" ? "assertive" : "polite"}" data-pretext-block="lock-height">
      <div class="runtime-banner-copy">${escapeHtml(message)}</div>
      <div class="runtime-banner-actions">
        <button class="ghost-button strong" type="button" data-client-action="refresh" data-focus-key="banner:refresh">${escapeHtml(t("header_resync"))}</button>
        <button class="ghost-button" type="button" data-client-action="toggle-diagnostics" data-focus-key="banner:toggle-diagnostics" aria-controls="diagnostics-panel" aria-expanded="${state.diagnosticsOpen ? "true" : "false"}" aria-pressed="${state.diagnosticsOpen ? "true" : "false"}">
          ${escapeHtml(state.diagnosticsOpen ? t("header_hide_diagnostics") : t("header_diagnostics"))}
        </button>
      </div>
    </section>
  `;
}

function recentEventSignal(): string {
  const recent = [...state.events].reverse().find((event) =>
    event.kind === "failover_promoted" ||
    event.kind === "failover_rejoined" ||
    event.kind === "replacement_invite",
  );
  if (!recent) {
    return "";
  }
  switch (recent.kind) {
    case "failover_promoted":
      return t("signal_failover_promoted");
    case "failover_rejoined":
      return t("signal_failover_rejoined");
    case "replacement_invite":
      return t("signal_replacement_ready");
    default:
      return "";
  }
}

function renderSafeView(): string {
  try {
    return renderView();
  } catch (error) {
    state.lastRenderError = errorMessage(error);
    return renderRenderRecoveryCard();
  }
}

function renderView(): string {
  if (!state.initialized && !state.bundle && !activeError()) {
    return `<section class="surface-card loading-card"><div class="loading-pip"></div><strong>${escapeHtml(t("button_busy"))}</strong></section>`;
  }

  const recoveryState = recoveryStateForBundle(state.bundle);
  if (recoveryState === "waiting_lobby") {
    return renderStateRecoveryCard(t("lobby_title"), t("status_waiting_lobby"));
  }
  if (recoveryState === "waiting_match") {
    return renderStateRecoveryCard(t("game_title_offline"), t("status_waiting_match"));
  }

  switch (currentView()) {
    case "lobby":
      return renderLobby();
    case "game":
      return renderGame();
    default:
      return renderSetup();
  }
}

function renderSetup(): string {
  return renderSetupScreen({
    locale: state.locale,
    playerName: state.playerName,
    relayURL: state.relayURL,
    transportMode: state.transportMode,
    t,
    escapeHtml,
    busyAttr,
    buttonLabel,
    transportOptions,
  });
}

function renderLobby(): string {
  const bundle = requireBundle();
  return renderLobbyScreen({
    bundle,
    panelTab: state.lobbyPanelTab,
    events: state.events,
    t,
    escapeHtml,
    busyAttr,
    buttonLabel,
    renderMetric,
    renderEventFeed,
    protocolLabel,
  });
}

function renderGame(): string {
  const bundle = requireBundle();
  return renderGameScreen({
    bundle,
    panelTab: state.gamePanelTab,
    events: state.events,
    isOnlineMode: isOnlineMode(),
    t,
    escapeHtml,
    busyAttr,
    buttonLabel,
    renderMetric,
    renderEventFeed,
    renderCard,
    protocolLabel,
    cardLabel,
    playerName,
    teamScore,
    localTeam,
    nextStake,
    raiseLabel,
    lastTrickCopy,
    seatPositions,
  });
}

function renderStateRecoveryCard(title: string, copy: string): string {
  return `
    <section class="surface-card loading-card">
      <div class="card-head">
        <div>
          <p class="eyebrow">${escapeHtml(t("game_runtime_stale_title"))}</p>
          <h3>${escapeHtml(title)}</h3>
        </div>
      </div>
      <p class="supporting-copy" data-pretext-block="lock-height">${escapeHtml(copy)}</p>
      <div class="desktop-action-row">
        <button class="ghost-button strong" type="button" data-client-action="refresh">${escapeHtml(t("header_resync"))}</button>
        <button class="ghost-button" type="button" data-client-action="toggle-diagnostics">${escapeHtml(t("header_diagnostics"))}</button>
      </div>
    </section>
  `;
}

function renderRenderRecoveryCard(): string {
  return renderStateRecoveryCard(t("game_runtime_stale_title"), t("status_render_recovery_copy"));
}

function renderDiagnostics(): string {
  if (!state.diagnosticsOpen || !state.bundle) {
    return "";
  }
  const bundle = state.bundle;
  const error = bundle.connection.last_error;
  const eventLog = bundle.diagnostics.event_log || [];
  const network = bundle.connection.network;
  const seatProtocols = seatProtocolLabel(network);
  const fallback = fallbackReasonLabel(network, t);

  return `
    <section class="surface-card diagnostics-card" id="diagnostics-panel" role="region" aria-labelledby="diagnostics-title">
      <div class="card-head">
        <div>
          <p class="eyebrow">${escapeHtml(t("header_diagnostics"))}</p>
          <h3 id="diagnostics-title">${escapeHtml(t("diagnostics_title"))}</h3>
        </div>
        <div class="desktop-action-row">
          <button class="ghost-button" type="button" data-client-action="refresh" data-focus-key="diagnostics:refresh">${escapeHtml(t("header_resync"))}</button>
          <form data-api-action="tick" data-form-id="tick">
            <input type="hidden" name="maxSteps" value="12">
            <button class="ghost-button strong" type="submit"${busyAttr("tick")}>${buttonLabel("tick", t("diagnostics_force_tick"))}</button>
          </form>
        </div>
      </div>
      <div class="diagnostics-grid">
        ${renderMetric(t("diagnostics_versions"), `core ${bundle.versions.core_api_version} · protocol ${bundle.versions.protocol_version} · schema ${bundle.versions.snapshot_schema_version}`)}
        ${renderMetric(t("connection_backlog"), String(bundle.diagnostics.event_backlog || 0))}
        ${renderMetric(t("connection_status"), bundle.connection.status)}
        ${renderMetric(t("connection_transport"), activeTransportLabel(network, t))}
        ${renderMetric(t("connection_requested_transport"), requestedTransportLabel(network, t))}
        ${renderMetric(t("connection_path"), connectionPathLabel(network, t))}
        ${renderMetric(t("diagnostics_mode"), state.lastMode || bundle.mode || "idle")}
        ${renderMetric(t("diagnostics_sequence"), String(state.lastSeenSequence))}
        ${renderMetric(t("diagnostics_last_action"), state.lastSubmittedAction ? describeAction(state.lastSubmittedAction) : "-")}
        ${renderMetric(t("diagnostics_refresh"), state.lastRefreshState)}
        ${seatProtocols ? renderMetric(t("connection_protocol_seats"), seatProtocols) : ""}
        ${error ? renderMetric(t("event_error"), `${error.code}: ${error.message}`) : ""}
        ${state.lastRefreshError ? renderMetric(t("diagnostics_refresh_error"), state.lastRefreshError) : ""}
        ${state.lastRenderError ? renderMetric(t("diagnostics_render_error"), state.lastRenderError) : ""}
      </div>
      ${fallback ? `<p class="supporting-copy diagnostics-summary">${escapeHtml(`${t("connection_fallback")}: ${fallback}`)}</p>` : ""}
      <div class="diagnostics-log-shell">
        <strong>${escapeHtml(t("diagnostics_event_log"))}</strong>
        <pre class="diagnostics-log" data-pretext-block="lock-height" data-pretext-whitespace="pre-wrap">${escapeHtml(eventLog.length > 0 ? eventLog.slice(-16).join("\n") : t("diagnostics_none"))}</pre>
      </div>
    </section>
  `;
}

function renderCard(card: Card, size: "tiny" | "small" | "regular" = "regular"): string {
  const red = card.Suit === "Copas" || card.Suit === "Ouros";
  return `
    <span class="card-face card-face-${size}${red ? " card-face-red" : ""}">
      <span class="card-corner">${escapeHtml(card.Rank)}${escapeHtml(suitSymbol(card.Suit))}</span>
      <span class="card-center">${escapeHtml(suitSymbol(card.Suit))}</span>
      <span class="card-corner card-corner-bottom">${escapeHtml(card.Rank)}${escapeHtml(suitSymbol(card.Suit))}</span>
    </span>
  `;
}

function renderMetric(label: string, value: string): string {
  return `<div class="metric"><span>${escapeHtml(label)}</span><strong>${escapeHtml(value)}</strong></div>`;
}

const HIDDEN_EVENT_KINDS = new Set([
  "match_updated",
  "lobby_updated",
  "rematch_updated",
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
  const invite = typeof payload.invite_key === "string" ? payload.invite_key : "";
  const code = typeof payload.code === "string" ? payload.code : "";
  const seatTag = typeof payload.seat === "number" ? t("event_seat_tag", payload.seat + 1) : "";
  const hostSeatTag = typeof payload.host_seat === "number" ? t("event_host_seat_tag", payload.host_seat + 1) : "";
  const detail = [author && text ? `${author}: ${text}` : "", text && !author ? text : "", code, message, seatTag, hostSeatTag, invite]
    .filter(Boolean)
    .join(" · ");
  return `[${time}] ${kindLabel}${detail ? ` · ${detail}` : ""}`;
}

function localizeLogLine(line: string): string {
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

  const acceptedRaise = line.match(/^(.+) aceitou (.+)\. Aposta agora vale (\d+)\.$/);
  if (acceptedRaise) {
    return t("game_log_accept", acceptedRaise[1], localizeRaiseText(acceptedRaise[2]), acceptedRaise[3]);
  }

  const foldedRaise = line.match(/^(.+) correu do truco\.$/);
  if (foldedRaise) {
    return t("game_log_fold", foldedRaise[1]);
  }

  const callRaise = line.match(/^(.+) pediu (truco|seis|nove|doze)!$/i);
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

  if (line.includes("Mão de Ferro")) {
    return t("game_log_mao_ferro");
  }

  const mao11 = line.match(/^Mão de 11 para (.+)\.$/);
  if (mao11) {
    return t("game_log_mao11", mao11[1]);
  }

  const handWin = line.match(/^(.+) venceu a mão \(\+(\d+)\)\.$/);
  if (handWin) {
    return t("game_log_hand_win", handWin[1], handWin[2]);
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
    case "doze":
      return t("raise_12");
    default:
      return raw;
  }
}

function applyBundle(bundle: SnapshotBundle, source: "snapshot" | "event"): boolean {
  const sequence = bundle.connection?.last_event_sequence || 0;
  if (!shouldApplyIncomingSequence(state.lastSeenSequence, sequence, source)) {
    return false;
  }

  const previousMode = state.lastMode;
  state.bundle = bundle;
  state.locale = bundle.locale || state.locale;
  state.lastSeenSequence = Math.max(state.lastSeenSequence, sequence);
  state.lastMode = bundle.mode || "idle";
  document.documentElement.lang = state.locale === "en-US" ? "en" : "pt-BR";
  localStorage.setItem(LOCALE_KEY, state.locale);

  if (state.lastMode !== previousMode) {
    if (state.lastMode === "idle" || state.lastMode === "host_lobby" || state.lastMode === "client_lobby") {
      state.lobbyPanelTab = "pulse";
    }
    if (state.lastMode === "idle" || state.lastMode === "offline_match" || state.lastMode === "host_match" || state.lastMode === "client_match") {
      state.gamePanelTab = "pulse";
    }
  }

  if (state.lastMode === "idle") {
    state.pendingAction = "";
    state.events = [];
  }

  return true;
}

async function reconcileSnapshot(
  action: string,
  expectation: MutationExpectation,
  isErrorRecovery: boolean,
): Promise<void> {
  try {
    await withTimeout(refreshSnapshot(), SNAPSHOT_TIMEOUT_MS, t("status_snapshot_timeout"));
    state.lastRefreshState = "ok";
    state.lastRefreshError = "";
  } catch (error) {
    state.lastRefreshState = "error";
    state.lastRefreshError = t("status_refresh_failed", describeAction(action), errorMessage(error));
    throw new Error(state.lastRefreshError);
  }

  if (isErrorRecovery) {
    return;
  }

  const mode = state.bundle?.mode || "idle";
  if (expectation.modes.length > 0 && !expectation.modes.includes(mode)) {
    state.lastRefreshState = "stale";
    throw new Error(t("status_transition_failed", describeAction(action), formatExpectedModes(expectation.modes), mode));
  }
}

function mutationExpectation(action: string): MutationExpectation {
  return { modes: expectedModesForAction(action), timeoutLabel: describeAction(action) };
}

function describeAction(action: string): string {
  switch (action) {
    case "startGame":
      return t("setup_offline_title");
    case "startOnlineHost":
      return t("setup_host");
    case "joinOnline":
      return t("setup_join");
    case "startOnlineMatch":
      return t("lobby_start");
    case "sendChat":
      return t("lobby_chat");
    case "closeSession":
    case "reset":
      return t("lobby_leave");
    default:
      return action;
  }
}

function formatExpectedModes(modes: string[]): string {
  if (modes.length === 0) {
    return "-";
  }
  return modes.join(", ");
}

async function withTimeout<T>(promise: Promise<T>, timeoutMs: number, message: string): Promise<T> {
  let timer = 0;
  try {
    return await Promise.race([
      promise,
      new Promise<T>((_, reject) => {
        timer = window.setTimeout(() => reject(new Error(message)), timeoutMs);
      }),
    ]);
  } finally {
    window.clearTimeout(timer);
  }
}

function syncMeasuredBlocks(): void {
  const blocks = root.querySelectorAll<HTMLElement>("[data-pretext-block]");
  for (const block of blocks) {
    const width = block.clientWidth;
    if (width <= 0) {
      continue;
    }
    const style = window.getComputedStyle(block);
    const whiteSpace = block.dataset.pretextWhitespace === "pre-wrap" ? "pre-wrap" : "normal";
    const key = `${style.font}|${whiteSpace}|${block.textContent || ""}`;
    let preparedText = preparedCache.get(key);
    if (!preparedText) {
      preparedText = prepare(block.textContent || "", style.font, { whiteSpace });
      preparedCache.set(key, preparedText);
    }
    const lineHeight = numericLineHeight(style);
    const result = layout(preparedText, width, lineHeight);
    block.style.minHeight = `${Math.ceil(result.height)}px`;
    block.dataset.pretextLines = String(result.lineCount);
  }
}

function numericLineHeight(style: CSSStyleDeclaration): number {
  const parsed = Number.parseFloat(style.lineHeight);
  if (Number.isFinite(parsed)) {
    return parsed;
  }
  const fontSize = Number.parseFloat(style.fontSize);
  return Number.isFinite(fontSize) ? fontSize * 1.3 : 22;
}

function localeOptions(active: LocaleCode): string {
  return [
    ["pt-BR", "Português (BR)"],
    ["en-US", "English (US)"],
  ]
    .map(([value, label]) => `<option value="${value}"${active === value ? " selected" : ""}>${label}</option>`)
    .join("");
}

function transportOptions(active: string): string {
  return [
    ["", t("transport_auto")],
    ["tcp_tls", t("transport_direct")],
    ["tailnet_tsnet_v1", "Tailnet"],
    ["relay_quic_v2", t("transport_relay")],
  ]
    .map(([value, label]) => `<option value="${value}"${active === value ? " selected" : ""}>${escapeHtml(label)}</option>`)
    .join("");
}

function formPayload(form: HTMLFormElement): Record<string, unknown> {
  const payload: Record<string, unknown> = {};
  const data = new FormData(form);
  data.forEach((value, key) => {
    if (typeof value !== "string") {
      return;
    }
    if (key === "faceDown") {
      payload[key] = value === "true";
      return;
    }
    if ((key === "cardIndex" || key === "numPlayers" || key === "slot" || key === "maxSteps") && /^-?\d+$/.test(value)) {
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
  if (typeof payload.relay_url === "string") {
    state.relayURL = payload.relay_url;
    localStorage.setItem(RELAY_KEY, state.relayURL);
  }
  if (typeof payload.transport_mode === "string") {
    state.transportMode = payload.transport_mode;
    localStorage.setItem(TRANSPORT_KEY, state.transportMode);
  }
}

async function copyInvite(button: HTMLElement): Promise<void> {
  const value = button.dataset.copyText || "";
  if (!value) {
    return;
  }
  try {
    await copyText(value);
    const orig = button.dataset.origLabel || button.textContent || t("invite_copy");
    button.dataset.origLabel = orig;
    button.textContent = t("copy_done");
    window.setTimeout(() => {
      button.textContent = button.dataset.origLabel || orig;
    }, 1000);
  } catch (error) {
    state.error = errorMessage(error);
    render();
  }
}

function busyAttr(formId: string): string {
  return state.busyForm === formId ? " disabled" : "";
}

function buttonLabel(formId: string, label: string): string {
  return state.busyForm === formId ? t("button_busy") : label;
}

function runtimeLastError(): string | null {
  const runtimeError = state.bundle?.connection.last_error;
  if (!runtimeError?.message) {
    return null;
  }
  return runtimeError.code ? `${runtimeError.code}: ${runtimeError.message}` : runtimeError.message;
}

function activeError(): string | null {
  return state.error || runtimeLastError();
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

function playerName(match: MatchSnapshot, playerId: number): string {
  return match.Players.find((player) => player.ID === playerId)?.Name || "?";
}

function teamScore(match: MatchSnapshot, team: number): number {
  return match.MatchPoints[String(team)] || 0;
}

function localTeam(match: MatchSnapshot, bundle: SnapshotBundle): number {
  const localPlayerID = bundle.ui.actions.local_player_id >= 0 ? bundle.ui.actions.local_player_id : match.CurrentPlayerIdx;
  return match.Players.find((player) => player.ID === localPlayerID)?.Team || 0;
}

function nextStake(current: number): number {
  switch (current) {
    case 1:
      return 3;
    case 3:
      return 6;
    case 6:
      return 9;
    case 9:
      return 12;
    default:
      return current;
  }
}

function raiseLabel(value: number): string {
  switch (value) {
    case 3:
      return t("raise_3");
    case 6:
      return t("raise_6");
    case 9:
      return t("raise_9");
    case 12:
      return t("raise_12");
    default:
      return String(value);
  }
}

function cardLabel(card: Card): string {
  return t("card_of", card.Rank, t(`suit_${card.Suit}`));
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

function protocolLabel(network?: SnapshotBundle["connection"]["network"]): string {
  if (!network) {
    return "-";
  }
  if (network.negotiated_protocol_version) {
    return `v${network.negotiated_protocol_version}`;
  }
  const versions = Object.values(network.seat_protocol_versions || {}).filter((value) => value > 0);
  if (versions.length === 0) {
    return "-";
  }
  return Array.from(new Set(versions)).sort((a, b) => a - b).map((value) => `v${value}`).join(", ");
}

function seatPositions(match: MatchSnapshot, bundle: SnapshotBundle): Map<number, string> {
  const positions = new Map<number, string>();
  const local = bundle.ui.actions.local_player_id >= 0 ? bundle.ui.actions.local_player_id : match.CurrentPlayerIdx;
  const layout = match.NumPlayers === 2 ? ["bottom", "top"] : ["bottom", "right", "top", "left"];
  for (const player of match.Players) {
    const offset = (player.ID - local + match.NumPlayers) % match.NumPlayers;
    positions.set(player.ID, layout[offset] || "top");
  }
  return positions;
}

function readLocale(raw: string | null): LocaleCode {
  return raw === "en-US" ? "en-US" : "pt-BR";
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

// Start bootstrap only after the entire module has been evaluated so every
// top-level const/let (including HIDDEN_EVENT_KINDS) is initialized before
// bootstrap() triggers its synchronous initial render().
void bootstrap();
