// Unit tests for web/invite.ts: direct WhatsApp invite gate routing and
// first-come, first-served role conflict detection.
import assert from "node:assert/strict";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import * as esbuild from "esbuild";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const outfile = path.join(mkdtempSync(path.join(tmpdir(), "invite-")), "invite.mjs");
await esbuild.build({
  entryPoints: [path.join(__dirname, "..", "web", "invite.ts")],
  bundle: true,
  format: "esm",
  outfile,
});
const inv = await import(pathToFileURL(outfile).href);

// --- shouldShowInviteGate ----------------------------------------------------
const base = {
  resolvedView: "setup",
  pendingInvite: "eyJ0b2tlbiI6ImFiYyJ9",
  agentMode: false,
  privacyOpen: false,
  tutorialOpen: false,
  queueActive: false,
};

// Direct invite link skips the homepage when in setup.
assert.equal(inv.shouldShowInviteGate(base), true);
// Blank or whitespace invite stays on homepage.
assert.equal(inv.shouldShowInviteGate({ ...base, pendingInvite: "" }), false);
assert.equal(inv.shouldShowInviteGate({ ...base, pendingInvite: "   " }), false);
// Active lobby, starting, or game always wins over invite gate.
assert.equal(inv.shouldShowInviteGate({ ...base, resolvedView: "lobby" }), false);
assert.equal(inv.shouldShowInviteGate({ ...base, resolvedView: "starting" }), false);
assert.equal(inv.shouldShowInviteGate({ ...base, resolvedView: "game" }), false);
// Overlays, queue, and agent auto-join keep their own screens.
assert.equal(inv.shouldShowInviteGate({ ...base, privacyOpen: true }), false);
assert.equal(inv.shouldShowInviteGate({ ...base, tutorialOpen: true }), false);
assert.equal(inv.shouldShowInviteGate({ ...base, queueActive: true }), false);
assert.equal(inv.shouldShowInviteGate({ ...base, agentMode: true }), false);

// --- actualGuestRole ---------------------------------------------------------
// Host is seat 0 -> seat 2 is partner (Team 1), seats 1 & 3 are opponents (Team 2).
assert.equal(inv.actualGuestRole(2, 0), "partner");
assert.equal(inv.actualGuestRole(1, 0), "opponent");
assert.equal(inv.actualGuestRole(3, 0), "opponent");
// Host migration to seat 1 -> seat 3 is partner, seats 0 & 2 are opponents.
assert.equal(inv.actualGuestRole(3, 1), "partner");
assert.equal(inv.actualGuestRole(0, 1), "opponent");
assert.equal(inv.actualGuestRole(2, 1), "opponent");

// --- resolveInviteRoleConflict (first-come, first-served) --------------------
// 4-player table: requested matches assigned -> no conflict notice.
assert.equal(inv.resolveInviteRoleConflict("partner", 2, 0, 4), "");
assert.equal(inv.resolveInviteRoleConflict("opponent", 1, 0, 4), "");
assert.equal(inv.resolveInviteRoleConflict("opponent", 3, 0, 4), "");
// 4-player table: second guest requested partner, fell back to opponent.
assert.equal(inv.resolveInviteRoleConflict("partner", 1, 0, 4), "partner_taken");
assert.equal(inv.resolveInviteRoleConflict("partner", 3, 0, 4), "partner_taken");
// 4-player table: third guest requested opponent, fell back to partner.
assert.equal(inv.resolveInviteRoleConflict("opponent", 2, 0, 4), "opponent_taken");
// 2-player table: no partner slot exists, so never report a false conflict.
assert.equal(inv.resolveInviteRoleConflict("partner", 1, 0, 2), "");
assert.equal(inv.resolveInviteRoleConflict("opponent", 1, 0, 2), "");
// Empty preference or host seat -> no conflict notice.
assert.equal(inv.resolveInviteRoleConflict("", 1, 0, 4), "");
assert.equal(inv.resolveInviteRoleConflict("partner", 0, 0, 4), "");

console.log("invite flow tests passed");
