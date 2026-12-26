import { translate } from "./i18n";
import type { GameVariant, LocaleCode } from "./types";

/**
 * End-of-match overlay markup (pure: no DOM, no app state).
 *
 * Both actions carry `data-agent-action` hooks, like every other
 * actionable button on the table (play/truco/accept/refuse). The overlay
 * covers the dock controls — which hold the other "Voltar ao menu"
 * button, inert under the modal — so without the hook here an agent
 * driving the page through [data-agent-action] cannot leave the
 * end-of-match screen at all (issue #370).
 */
export interface EndOfMatchOverlayOptions {
  locale: LocaleCode;
  youWon: boolean;
  usScore: number;
  themScore: number;
  online: boolean;
  playerName: string;
  numPlayers: number;
  variant: GameVariant;
  /** Form id currently submitting ("reset" | "rematchGame" | ""), if any. */
  busyForm: string;
}

function escapeHtml(value: string): string {
  return value
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}

export function renderEndOfMatchOverlay(options: EndOfMatchOverlayOptions): string {
  const t = (key: string, ...args: Array<string | number>): string =>
    translate(options.locale, key, ...args);
  const busyAttr = (formId: string): string =>
    options.busyForm === formId ? " disabled" : "";
  const buttonLabel = (formId: string, label: string): string =>
    options.busyForm === formId ? t("button_busy") : label;
  const { youWon, usScore, themScore, online } = options;
  return `
    <div class="overlay-layer overlay-layer-end">
      <div class="overlay-card overlay-card-${youWon ? "win" : "loss"}" role="dialog" aria-modal="true" aria-labelledby="match-result-title">
        <p class="eyebrow">${escapeHtml(t("status_match_end"))}</p>
        <h2 id="match-result-title">${escapeHtml(youWon ? t("overlay_win") : t("overlay_loss"))}</h2>
        <p class="overlay-subtitle">${escapeHtml(youWon ? t("overlay_win_sub") : t("overlay_loss_sub"))}</p>
        <div class="overlay-final-score">
          <div class="overlay-score-block overlay-score-us">
            <span>${escapeHtml(t("team_us"))}</span>
            <strong>${usScore}</strong>
          </div>
          <span class="overlay-score-divider" aria-hidden="true">×</span>
          <div class="overlay-score-block">
            <span>${escapeHtml(t("team_them"))}</span>
            <strong>${themScore}</strong>
          </div>
        </div>
        <div class="overlay-actions">
          ${!online ? `
            <form data-api-action="startGame" data-form-id="rematchGame">
              <input type="hidden" name="name" value="${escapeHtml(options.playerName || t("name_placeholder"))}">
              <input type="hidden" name="numPlayers" value="${options.numPlayers}">
              <input type="hidden" name="variant" value="${options.variant}">
              <button class="primary-button" data-agent-action="rematch" type="submit"${busyAttr("rematchGame")}>${buttonLabel("rematchGame", t("game_new_match_btn"))}</button>
            </form>
          ` : ""}
          <form data-api-action="reset" data-form-id="reset">
            <button class="${online ? "primary-button" : "ghost-button"}" data-agent-action="reset" type="submit"${busyAttr("reset")}>${buttonLabel("reset", t("game_play_again"))}</button>
          </form>
        </div>
      </div>
    </div>
  `;
}
