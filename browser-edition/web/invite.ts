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
 * (host name, variant, player count). Purely cosmetic/UX — the authoritative
 * table config always comes from the host after joining.
 */
export function parseInviteMeta(search: string): InviteMeta {
  const params = new URLSearchParams(search);
  const rawHost = (params.get("anfitriao") || params.get("host") || "")
    .replace(/\s+/g, " ")
    .trim()
    .slice(0, 24);
  const rawVariant = (params.get("variante") || params.get("variant") || "").trim().toLowerCase();
  const variant: GameVariant | "" =
    rawVariant === "mineiro" ? "mineiro" : rawVariant === "paulista" ? "paulista" : "";
  const rawPlayers = (params.get("jogadores") || params.get("players") || "").trim();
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
 * Preserves `?convite=<key>` and appends optional human-friendly hints so the
 * guest's invite gate greets them by host name, variant, and format.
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
  const hostName = (meta?.hostName || "").replace(/\s+/g, " ").trim().slice(0, 24);
  if (hostName) {
    url.searchParams.set("anfitriao", hostName);
  }
  if (meta?.variant === "paulista" || meta?.variant === "mineiro") {
    url.searchParams.set("variante", meta.variant);
  }
  if (meta?.numPlayers === 2 || meta?.numPlayers === 4) {
    url.searchParams.set("jogadores", String(meta.numPlayers));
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
