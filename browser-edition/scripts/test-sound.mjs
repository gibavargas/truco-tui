// Unit tests for web/sound.ts (pure event -> note-plan mapping).
// Bundles the TS module with esbuild into a temp file, like the other
// script tests: no browser or AudioContext needed.
import assert from "node:assert/strict";
import { mkdtempSync, readFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import * as esbuild from "esbuild";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const outfile = path.join(mkdtempSync(path.join(tmpdir(), "sound-")), "sound.mjs");
await esbuild.build({
  entryPoints: [path.join(__dirname, "..", "web", "sound.ts")],
  bundle: true,
  format: "esm",
  outfile,
});
const { soundPlan, parseSoundPref, soundPrefValue, MASTER_GAIN } = await import(
  pathToFileURL(outfile).href
);

const peak = (notes) => Math.max(...notes.map((n) => n.gain));
const topFreq = (notes) => Math.max(...notes.map((n) => n.freq));
const span = (notes) => Math.max(...notes.map((n) => n.at + n.dur));

// The raise ladder escalates: each rung (truco, seis, nove/dez, doze)
// shouts higher, louder and longer than the one below, in both variants
// (the rung, not the stake, drives the sound).
for (const byUs of [true, false]) {
  const rungs = [1, 2, 3, 4].map((level) => soundPlan({ kind: "raise", level, byUs }));
  for (let i = 1; i < rungs.length; i++) {
    assert.ok(topFreq(rungs[i]) > topFreq(rungs[i - 1]), `raise rung ${i + 1} higher`);
    assert.ok(peak(rungs[i]) > peak(rungs[i - 1]), `raise rung ${i + 1} louder`);
    assert.ok(span(rungs[i]) > span(rungs[i - 1]), `raise rung ${i + 1} longer`);
  }
  // An opponent's shout carries further than your own call.
  assert.ok(
    peak(soundPlan({ kind: "raise", level: 1, byUs: false }))
      > peak(soundPlan({ kind: "raise", level: 1, byUs: true })),
    "opponent raise louder than own",
  );
}
// Out-of-range rungs clamp instead of exploding.
assert.deepEqual(
  soundPlan({ kind: "raise", level: 99, byUs: true }),
  soundPlan({ kind: "raise", level: 4, byUs: true }),
);
assert.deepEqual(
  soundPlan({ kind: "raise", level: 0, byUs: true }),
  soundPlan({ kind: "raise", level: 1, byUs: true }),
);

// Accept is grounded (pitch falls to a low thump); fold slides down away.
const accept = soundPlan({ kind: "accept", byUs: false });
assert.ok(accept[0].glideTo < accept[0].freq, "accept settles down");
const fold = soundPlan({ kind: "fold", byUs: false });
assert.ok(fold[0].glideTo <= fold[0].freq / 2, "fold slides down an octave");

// Cards: own slap is present but modest, others quieter, manilha stings,
// zap (strongest card) stings brightest.
const own = soundPlan({ kind: "card", own: true, manilha: false, zap: false });
const other = soundPlan({ kind: "card", own: false, manilha: false, zap: false });
assert.equal(own[0].source, "noise");
assert.ok(peak(other) < peak(own), "other players' cards quieter");
const manilha = soundPlan({ kind: "card", own: false, manilha: true, zap: false });
const zap = soundPlan({ kind: "card", own: false, manilha: true, zap: true });
assert.ok(manilha.length > other.length, "manilha adds a sting");
assert.ok(topFreq(zap) > topFreq(manilha), "zap stings brightest");

// Wins rise, losses fall; the turn nudge is the quietest cue on the table.
const handUs = soundPlan({ kind: "hand", result: "us" });
assert.ok(handUs.at(-1).freq > handUs[0].freq, "hand win rises");
const handThem = soundPlan({ kind: "hand", result: "them" });
assert.ok(handThem.at(-1).freq < handThem[0].freq, "hand loss falls");
assert.ok(
  peak(soundPlan({ kind: "turn" })) < peak(other),
  "turn cue quieter than a card slap",
);
assert.ok(
  span(soundPlan({ kind: "match", result: "us" })) > span(handUs),
  "match win outlasts hand win",
);

// Nothing is loud: every plan stays under the master ceiling's headroom.
const events = [
  { kind: "card", own: true, manilha: true, zap: true },
  { kind: "raise", level: 4, byUs: false },
  { kind: "accept", byUs: false },
  { kind: "fold", byUs: false },
  { kind: "trick", result: "us" },
  { kind: "hand", result: "us" },
  { kind: "match", result: "us" },
  { kind: "special", ferro: true },
  { kind: "deal" },
  { kind: "turn" },
  { kind: "join" },
  { kind: "preview" },
];
for (const event of events) {
  const notes = soundPlan(event);
  assert.ok(notes.length > 0, `${event.kind} makes a sound`);
  assert.ok(peak(notes) <= 0.85, `${event.kind} peak gain sane`);
  assert.ok(span(notes) < 1.5, `${event.kind} does not drag`);
}
assert.ok(MASTER_GAIN <= 0.5, "master gain conservative");

// Preference: on by default, only an explicit "off" silences the table.
assert.equal(parseSoundPref(null), true);
assert.equal(parseSoundPref(undefined), true);
assert.equal(parseSoundPref("on"), true);
assert.equal(parseSoundPref("off"), false);
assert.equal(soundPrefValue(true), "on");
assert.equal(soundPrefValue(false), "off");

// Privacy guard: synthesis only — no audio assets, no network, no CDN.
const source = readFileSync(path.join(__dirname, "..", "web", "sound.ts"), "utf8");
for (const banned of ["http://", "https://", "fetch(", "XMLHttpRequest", '".mp3', '".wav', '".ogg', "decodeAudioData"]) {
  assert.ok(!source.includes(banned), `sound.ts must not reference ${banned}`);
}

console.log("test-sound: ok");
