// Pure variant + view-transition logic for the browser edition.
//
// Kept free of DOM/state so scripts/test-variant-transitions.mjs can bundle
// and exercise it directly (same pattern as boot-progress.ts). The core
// (internal/truco) stays authoritative for rules; this module only mirrors
// the display-side facts the UI needs: stake ladders, fixed manilhas, the
// special-hand threshold, and which screen a snapshot bundle belongs on.

import type { Card, GameVariant, SnapshotBundle } from "./types";

export type { GameVariant };

export const GAME_VARIANTS: GameVariant[] = ["paulista", "mineiro"];

/** Unknown/absent values mean paulista, matching the core payload contract. */
export function normalizeVariant(raw: unknown): GameVariant {
  return typeof raw === "string" && raw.trim().toLowerCase() === "mineiro"
    ? "mineiro"
    : "paulista";
}

export function isMineiro(variant: GameVariant): boolean {
  return variant === "mineiro";
}

/**
 * Variant of the current session/match. During a match the snapshot's
 * `Variant` is authoritative; in the lobby the host-announced
 * `lobby.variant` wins over the mirrored top-level field, so a guest sees
 * the table's variant before the match starts.
 */
export function bundleVariant(
  bundle: Pick<SnapshotBundle, "variant" | "lobby" | "match"> | null | undefined,
): GameVariant {
  if (!bundle) {
    return "paulista";
  }
  if (bundle.match) {
    return normalizeVariant(bundle.match.Variant ?? bundle.variant);
  }
  if (bundle.lobby?.variant) {
    return normalizeVariant(bundle.lobby.variant);
  }
  return normalizeVariant(bundle.variant);
}

/** Accepted stakes in ascending order, starting with the opening stake. */
export function stakeLadder(variant: GameVariant): number[] {
  return isMineiro(variant) ? [2, 4, 6, 10, 12] : [1, 3, 6, 9, 12];
}

export function initialStake(variant: GameVariant): number {
  return stakeLadder(variant)[0];
}

/** Stake a raise from `current` asks for; `current` itself at the top. */
export function nextStakeFor(variant: GameVariant, current: number): number {
  const ladder = stakeLadder(variant);
  const idx = ladder.indexOf(current);
  return idx >= 0 && idx + 1 < ladder.length ? ladder[idx + 1] : current;
}

/** Score that triggers mão de dez/onze (and ferro when both teams sit on it). */
export function specialHandThreshold(variant: GameVariant): number {
  return isMineiro(variant) ? 10 : 11;
}

/** What the special hand is worth when the threshold team plays it. */
export function specialHandPlayStake(variant: GameVariant): number {
  return isMineiro(variant) ? 4 : 3;
}

/** What the opponents score when the threshold team runs from it. */
export function specialHandRefuseStake(variant: GameVariant): number {
  return isMineiro(variant) ? 2 : 1;
}

/** What mão de ferro is worth. */
export function ferroStake(variant: GameVariant): number {
  return isMineiro(variant) ? 2 : 1;
}

/** Fixed mineiro manilhas, strongest first (zap > copas > espadilha > pica-fumo). */
export const MINEIRO_MANILHAS: ReadonlyArray<Card & { nickname: string }> = [
  { Rank: "4", Suit: "Paus", nickname: "zap" },
  { Rank: "7", Suit: "Copas", nickname: "copas" },
  { Rank: "A", Suit: "Espadas", nickname: "espadilha" },
  { Rank: "7", Suit: "Ouros", nickname: "pica-fumo" },
];

const NORMAL_RANK_POWER: Record<string, number> = {
  "4": 1,
  "5": 2,
  "6": 3,
  "7": 4,
  Q: 5,
  J: 6,
  K: 7,
  A: 8,
  "2": 9,
  "3": 10,
};

const MANILHA_SUIT_POWER: Record<string, number> = {
  Ouros: 1,
  Espadas: 2,
  Copas: 3,
  Paus: 4,
};

/**
 * Whether a card is a manilha. Mineiro manilhas are the four fixed cards
 * (the dynamic `manilhaRank` is empty there); paulista manilhas are every
 * card of the rank after the vira.
 */
export function isManilhaCard(
  card: Card,
  variant: GameVariant,
  manilhaRank: string,
): boolean {
  if (!card || !card.Rank) {
    return false;
  }
  if (isMineiro(variant)) {
    return MINEIRO_MANILHAS.some(
      (fixed) => fixed.Rank === card.Rank && fixed.Suit === card.Suit,
    );
  }
  return manilhaRank !== "" && card.Rank === manilhaRank;
}

/** Display-side card strength (leading-card highlight only; core decides). */
export function cardPowerFor(
  card: Card,
  variant: GameVariant,
  manilhaRank: string,
): number {
  if (isMineiro(variant)) {
    const idx = MINEIRO_MANILHAS.findIndex(
      (fixed) => fixed.Rank === card.Rank && fixed.Suit === card.Suit,
    );
    if (idx >= 0) {
      return 100 + (MINEIRO_MANILHAS.length - idx);
    }
  } else if (manilhaRank && card.Rank === manilhaRank) {
    return 100 + (MANILHA_SUIT_POWER[card.Suit] || 0);
  }
  return NORMAL_RANK_POWER[card.Rank] || 0;
}

// ---------------------------------------------------------------------------
// Lobby -> table transition
// ---------------------------------------------------------------------------

export type ViewName = "setup" | "lobby" | "starting" | "game";

export interface ViewBundleLike {
  mode?: string;
  match?: unknown;
  lobby?: { started?: boolean } | null;
}

/**
 * Which screen a bundle belongs on.
 *
 * - A present match always wins: everyone in the lobby (host, guest,
 *   invite joiner) is dragged to the table with no click, whatever the
 *   mode string still says.
 * - `lobby.started`, a `*_match` mode, or a remembered `match_started`
 *   event without a match yet means the host started and the snapshot is
 *   still in flight: show the "starting" lobby state instead of flashing
 *   the setup screen or a broken empty table. Polling continues and the
 *   next bundle with a match lands on "game".
 */
export function resolveView(
  bundle: ViewBundleLike | null | undefined,
  matchStartedSeen = false,
): ViewName {
  if (!bundle) {
    return "setup";
  }
  if (bundle.match) {
    return "game";
  }
  const mode = bundle.mode || "idle";
  if (mode === "spectator" && bundle.lobby) {
    return bundle.lobby.started ? "starting" : "lobby";
  }
  const inOnlineSession = mode.includes("lobby") || mode.includes("match");
  if (inOnlineSession && (bundle.lobby?.started || mode.includes("match") || matchStartedSeen)) {
    return "starting";
  }
  if (mode.includes("lobby")) {
    return "lobby";
  }
  return "setup";
}

/**
 * Tracks the `match_started` event across bundles: set when the event
 * arrives before the match snapshot, cleared once the match is present or
 * the session is gone (idle/setup), so a stale event can never resurrect
 * the "starting" screen after leaving.
 */
export function nextMatchStartedSeen(
  previous: boolean,
  bundle: ViewBundleLike | null | undefined,
  freshEventKinds: string[],
): boolean {
  if (!bundle || bundle.match) {
    return false;
  }
  const mode = bundle.mode || "idle";
  if (!mode.includes("lobby") && !mode.includes("match")) {
    return false;
  }
  return previous || freshEventKinds.includes("match_started");
}
