// Pure invite-link routing, share-link metadata, and role-conflict helpers
// for the browser edition. Kept free of DOM/state so scripts/test-invite-flow.mjs
// can bundle and test it directly (same pattern as variant.ts and matchmaking.ts).

import type { GameVariant } from "./types";
import type { ViewName } from "./variant";

export type InviteRoleChoice = "partner" | "opponent";
export type InviteRoleConflict = "" | "partner_taken" | "opponent_taken";

export interface InviteMeta {
  hostName: string;
  variant: GameVariant | "";
  numPlayers: 2 | 4 | 0;
}

export interface InviteGateInput {
  resolvedView: ViewName;
  pendingInvite: string;
  agentMode: boolean;
  privacyOpen: boolean;
  tutorialOpen: boolean;
  queueActive: boolean;
}

export const EMPTY_INVITE_META: InviteMeta = {
  hostName: "",
  variant: "",
  numPlayers: 0,
};

/**
 * Extracts optional human-friendly display hints from a shared invite URL
 * (host name, variant, player count). Reads the URL fragment (#...) first so
 * cosmetic metadata never hits server access logs, with query-string fallback
 * for compatibility. Purely cosmetic/UX — the authoritative table config always
 * comes from the host after joining.
 */
export function parseInviteMeta(search: string, hash = ""): InviteMeta {
  const hashRaw = hash.startsWith("#") ? hash.slice(1) : hash;
  const hashParams = new URLSearchParams(hashRaw);
  const queryParams = new URLSearchParams(search);
  const get = (...keys: string[]): string => {
    for (const key of keys) {
      const fromHash = hashParams.get(key);
      if (fromHash !== null && fromHash.trim() !== "") return fromHash;
    }
    for (const key of keys) {
      const fromQuery = queryParams.get(key);
      if (fromQuery !== null && fromQuery.trim() !== "") return fromQuery;
    }
    return "";
  };
  const rawHost = get("anfitriao", "host")
    .replace(/\s+/g, " ")
    .trim()
    .slice(0, 24);
  const rawVariant = get("variante", "variant").trim().toLowerCase();
  const variant: GameVariant | "" =
    rawVariant === "mineiro" ? "mineiro" : rawVariant === "paulista" ? "paulista" : "";
  const rawPlayers = get("jogadores", "players").trim();
  const numPlayers: 2 | 4 | 0 = rawPlayers === "2" ? 2 : rawPlayers === "4" ? 4 : 0;
  return { hostName: rawHost, variant, numPlayers };
}

/**
 * In a 1v1 (2-player) table there is no partner slot, so skip the side
 * selector completely and let the guest enter with just their name.
 */
export function shouldAskInviteRole(meta: InviteMeta): boolean {
  return meta.numPlayers !== 2;
}

/**
 * Builds the shareable invite URL sent over WhatsApp or copied from the lobby.
 * Keeps only `?convite=<key>` in the query string and puts cosmetic display
 * hints (`anfitriao`, `variante`, `jogadores`) in the URL fragment so the
 * host's nickname never appears in HTTP server access logs.
 */
export function buildInviteLinkUrl(
  baseHref: string,
  inviteKey: string,
  meta?: Partial<InviteMeta>,
): string {
  const url = new URL(baseHref);
  url.search = "";
  url.hash = "";
  url.searchParams.set("convite", inviteKey);
  const frag = new URLSearchParams();
  const hostName = (meta?.hostName || "").replace(/\s+/g, " ").trim().slice(0, 24);
  if (hostName) {
    frag.set("anfitriao", hostName);
  }
  if (meta?.variant === "paulista" || meta?.variant === "mineiro") {
    frag.set("variante", meta.variant);
  }
  if (meta?.numPlayers === 2 || meta?.numPlayers === 4) {
    frag.set("jogadores", String(meta.numPlayers));
  }
  const fragStr = frag.toString();
  if (fragStr) {
    url.hash = fragStr;
  }
  return url.toString();
}

/**
 * When a guest lands from a shared invite link (e.g. WhatsApp ?convite=...)
 * and is not already in a lobby/match/overlay/agent-autojoin flow, skip the
 * full homepage and show the focused invite-join gate directly.
 */
export function shouldShowInviteGate(input: InviteGateInput): boolean {
  if (input.privacyOpen || input.tutorialOpen || input.queueActive || input.agentMode) {
    return false;
  }
  return input.resolvedView === "setup" && input.pendingInvite.trim() !== "";
}

/** Actual team relation between a guest seat and the host seat. */
export function actualGuestRole(localSeat: number, hostSeat: number): InviteRoleChoice {
  return (localSeat % 2) === (hostSeat % 2) ? "partner" : "opponent";
}

/**
 * First-come, first-served conflict check: if the guest requested partner or
 * opponent on a 4-player table and the host assigned the opposite side because
 * the requested side was already full, return the matching notice code.
 */
export function resolveInviteRoleConflict(
  requested: InviteRoleChoice | "",
  localSeat: number,
  hostSeat: number,
  numPlayers: number,
): InviteRoleConflict {
  if (!requested || numPlayers < 4 || localSeat < 0 || hostSeat < 0 || localSeat === hostSeat) {
    return "";
  }
  const actual = actualGuestRole(localSeat, hostSeat);
  if (requested === "partner" && actual === "opponent") {
    return "partner_taken";
  }
  if (requested === "opponent" && actual === "partner") {
    return "opponent_taken";
  }
  return "";
}

export type JoinErrorKind = "" | "session_full" | "session_expired" | "invalid_invite";

/**
 * Maps raw join failures (relay codes wrapped by the Go client, e.g.
 * "relay http status 429 (session_full)") to a guest-friendly category.
 * Returns "" for anything unrecognized so callers keep the original message.
 */
export function classifyJoinError(raw: string): JoinErrorKind {
  const msg = (raw || "").toLowerCase();
  if (msg.includes("session_full")) return "session_full";
  if (msg.includes("session_expired") || msg.includes("room_not_found") || msg.includes("room not found")) return "session_expired";
  if (
    msg.includes("auth_failed") ||
    msg.includes("invalid_invite") ||
    msg.includes("invalid invite") ||
    msg.includes("invalid_room_code") ||
    msg.includes("invalid room code") ||
    msg.includes("invalid ticket") ||
    msg.includes("ticket_invalid")
  ) {
    return "invalid_invite";
  }
  return "";
}
