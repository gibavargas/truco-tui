// Pure invite-link routing & role-conflict helpers for the browser edition.
// Kept free of DOM/state so scripts/test-invite-flow.mjs can bundle and test it
// directly (same pattern as variant.ts and matchmaking.ts).

import type { ViewName } from "./variant";

export type InviteRoleChoice = "partner" | "opponent";
export type InviteRoleConflict = "" | "partner_taken" | "opponent_taken";

export interface InviteGateInput {
  resolvedView: ViewName;
  pendingInvite: string;
  agentMode: boolean;
  privacyOpen: boolean;
  tutorialOpen: boolean;
  queueActive: boolean;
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
