// Synthesized table sounds for the browser edition (WebAudio, no assets).
//
// Design notes (rules + social dynamics of truco, paulista and mineiro):
// - The raise is a shout across the table ("Truco!", "Seis!", "Nove/Dez!",
//   "Doze!"), so each rung of the ladder gets a louder, higher, longer
//   two-note call: you can hear how deep the hand went without looking.
//   The ladder itself differs per variant (paulista 3-6-9-12, mineiro
//   4-6-10-12); the caller passes the rung (1-4), not the stake.
// - Accepting is a firm, grounded thump ("vem!"); folding is a descending
//   slide — running away sounds like running away.
// - A manilha hitting the table gets a short bright sting (the zap, the
//   strongest card in both variants, a touch brighter still), because at a
//   real table that is the moment everyone reacts.
// - Your own card is a soft slap; other players' cards are slightly
//   quieter still, so a long match does not turn into noise. The turn cue
//   is the softest sound here — it only has to nudge, the banner already
//   says whose turn it is. Sound is always a reinforcement, never the
//   only channel: every event below already has a visual equivalent.
// - Mão de onze/dez and mão de ferro get a tense low sting: no truco is
//   allowed there, the decision itself is the drama.
//
// Everything is synthesized locally: no audio files, no network requests,
// nothing for the privacy policy to disclose beyond the preference flag
// the UI persists next to the other truco-browser-* keys. The pure
// event -> plan mapping is exported so scripts/test-sound.mjs can assert
// the ladder escalation and the no-external-asset property without a
// browser.

export type SoundEvent =
  | { kind: "card"; own: boolean; manilha: boolean; zap: boolean }
  | { kind: "raise"; level: number; byUs: boolean }
  | { kind: "accept"; byUs: boolean }
  | { kind: "fold"; byUs: boolean }
  | { kind: "trick"; result: "us" | "them" | "tie" }
  | { kind: "hand"; result: "us" | "them" }
  | { kind: "match"; result: "us" | "them" }
  | { kind: "special"; ferro: boolean }
  | { kind: "deal" }
  | { kind: "turn" }
  | { kind: "join" }
  | { kind: "preview" };

export interface SoundNote {
  /** "tone" = oscillator, "noise" = filtered noise burst (card slap). */
  source: "tone" | "noise";
  /** Start offset from the event, in seconds. */
  at: number;
  /** Duration in seconds. */
  dur: number;
  /** Oscillator frequency in Hz (tone) or bandpass centre in Hz (noise). */
  freq: number;
  /** Optional pitch glide target in Hz (tone only). */
  glideTo?: number;
  wave: OscillatorType;
  /** Peak gain, 0..1 before the master volume. */
  gain: number;
}

const tone = (
  at: number,
  dur: number,
  freq: number,
  gain: number,
  wave: OscillatorType = "triangle",
  glideTo?: number,
): SoundNote => ({ source: "tone", at, dur, freq, gain, wave, glideTo });

const slap = (at: number, gain: number, freq = 1800): SoundNote => ({
  source: "noise",
  at,
  dur: 0.07,
  freq,
  gain,
  wave: "triangle",
});

/** Master ceiling: table sounds sit under conversation, never over it. */
export const MASTER_GAIN = 0.5;

/**
 * Pure mapping from a game event to the notes that voice it.
 * Raise levels are ladder rungs: 1 truco, 2 seis, 3 nove/dez, 4 doze.
 */
export function soundPlan(event: SoundEvent): SoundNote[] {
  switch (event.kind) {
    case "card": {
      const notes = [slap(0, event.own ? 0.5 : 0.34, event.own ? 2100 : 1600)];
      if (event.manilha) {
        // The table reacts: short bright sting, zap brightest of all.
        notes.push(tone(0.03, 0.16, event.zap ? 1318 : 1046, 0.32, "triangle"));
        notes.push(tone(0.03, 0.22, event.zap ? 1975 : 1568, 0.16, "sine"));
      }
      return notes;
    }
    case "raise": {
      const level = Math.min(4, Math.max(1, Math.round(event.level)));
      // Each rung shouts higher and a little louder/longer than the last.
      const base = 392 * Math.pow(2, (level - 1) * 0.25); // G4 -> ~B4
      const gain = (event.byUs ? 0.42 : 0.55) + (level - 1) * 0.07;
      const step = 0.11;
      const notes = [
        tone(0, 0.13, base, gain, "square"),
        tone(step, 0.2 + level * 0.03, base * 1.335, gain, "square"),
      ];
      if (level >= 3) {
        // Nove/dez and doze get a third push, like the voice cracking up.
        notes.push(tone(step * 2, 0.22 + level * 0.02, base * 1.5, gain, "square"));
      }
      return notes;
    }
    case "accept":
      // Firm and grounded: one low thump with a short confirming tick.
      return [
        tone(0, 0.18, 196, event.byUs ? 0.5 : 0.6, "triangle", 147),
        slap(0.02, 0.22, 900),
      ];
    case "fold":
      // Descending slide: somebody ran.
      return [
        tone(0, 0.34, 523, event.byUs ? 0.34 : 0.44, "sine", 247),
        slap(0.05, 0.16, 700),
      ];
    case "trick":
      if (event.result === "tie") {
        return [tone(0, 0.14, 440, 0.26), tone(0.12, 0.14, 440, 0.26)];
      }
      return event.result === "us"
        ? [tone(0, 0.12, 659, 0.3), tone(0.1, 0.18, 880, 0.3)]
        : [tone(0, 0.12, 392, 0.28), tone(0.1, 0.18, 330, 0.28)];
    case "hand":
      return event.result === "us"
        ? [tone(0, 0.14, 523, 0.36), tone(0.12, 0.14, 659, 0.36), tone(0.24, 0.3, 784, 0.4)]
        : [tone(0, 0.14, 440, 0.32), tone(0.12, 0.14, 392, 0.32), tone(0.24, 0.3, 330, 0.34)];
    case "match":
      return event.result === "us"
        ? [
            tone(0, 0.16, 523, 0.42),
            tone(0.14, 0.16, 659, 0.42),
            tone(0.28, 0.16, 784, 0.42),
            tone(0.42, 0.5, 1046, 0.46),
            slap(0.42, 0.2, 2400),
          ]
        : [
            tone(0, 0.18, 392, 0.36),
            tone(0.16, 0.18, 370, 0.36),
            tone(0.32, 0.18, 349, 0.36),
            tone(0.48, 0.55, 262, 0.38),
          ];
    case "special":
      // Mão de onze/dez (and ferro, tenser): low pulse, no truco allowed.
      return event.ferro
        ? [tone(0, 0.22, 185, 0.5, "triangle", 175), tone(0.2, 0.3, 185, 0.5, "triangle", 165)]
        : [tone(0, 0.2, 220, 0.42, "triangle", 208), tone(0.18, 0.26, 220, 0.42, "triangle", 196)];
    case "deal":
      // A quick shuffle riffle as the new hand lands.
      return [slap(0, 0.2, 2600), slap(0.07, 0.24, 2200), slap(0.14, 0.2, 2800), slap(0.22, 0.26, 1900)];
    case "turn":
      return [tone(0, 0.09, 988, 0.14, "sine")];
    case "join":
      return [tone(0, 0.1, 784, 0.24, "sine"), tone(0.09, 0.16, 1046, 0.24, "sine")];
    case "preview":
      // Toggling sound on answers with a card slap plus a friendly tick,
      // so the player hears the volume they just chose.
      return [slap(0, 0.45, 2100), tone(0.06, 0.14, 880, 0.28, "sine")];
  }
}

/** localStorage values for the sound preference ("on" is the default). */
export function parseSoundPref(raw: string | null | undefined): boolean {
  return raw !== "off";
}

export function soundPrefValue(enabled: boolean): string {
  return enabled ? "on" : "off";
}

/**
 * WebAudio player. The context is created/resumed only from a user
 * gesture (`unlock`, wired to pointer/key input and to the toggle), so
 * autoplay policies are respected and nothing sounds before the player
 * has interacted with the page. Events that arrive while locked or
 * disabled are dropped, never queued.
 */
export class TableSounds {
  private ctx: AudioContext | null = null;
  private master: GainNode | null = null;
  private noiseBuffer: AudioBuffer | null = null;
  enabled: boolean;

  constructor(enabled: boolean) {
    this.enabled = enabled;
  }

  /** Call from any user gesture; safe to call repeatedly. */
  unlock(): void {
    if (!this.enabled) {
      return;
    }
    const ctx = this.ensureContext();
    if (ctx && ctx.state === "suspended") {
      void ctx.resume().catch(() => undefined);
    }
  }

  setEnabled(enabled: boolean): void {
    this.enabled = enabled;
    if (enabled) {
      this.unlock();
    }
  }

  play(event: SoundEvent, delayMs = 0): void {
    if (!this.enabled) {
      return;
    }
    const ctx = this.ctx;
    if (!ctx || ctx.state !== "running" || !this.master) {
      return; // still locked (no gesture yet): drop, do not queue
    }
    const start = ctx.currentTime + Math.max(0, delayMs) / 1000;
    for (const note of soundPlan(event)) {
      this.schedule(note, start + note.at);
    }
  }

  private ensureContext(): AudioContext | null {
    if (this.ctx) {
      return this.ctx;
    }
    const Ctor = window.AudioContext
      || (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
    if (!Ctor) {
      return null;
    }
    this.ctx = new Ctor();
    const compressor = this.ctx.createDynamicsCompressor();
    compressor.threshold.value = -18;
    compressor.ratio.value = 8;
    compressor.connect(this.ctx.destination);
    this.master = this.ctx.createGain();
    this.master.gain.value = MASTER_GAIN;
    this.master.connect(compressor);
    return this.ctx;
  }

  private schedule(note: SoundNote, when: number): void {
    const ctx = this.ctx!;
    const gain = ctx.createGain();
    gain.gain.setValueAtTime(0, when);
    gain.gain.linearRampToValueAtTime(note.gain, when + 0.008);
    gain.gain.exponentialRampToValueAtTime(0.0001, when + note.dur);
    gain.connect(this.master!);

    if (note.source === "noise") {
      const source = ctx.createBufferSource();
      source.buffer = this.noise();
      const filter = ctx.createBiquadFilter();
      filter.type = "bandpass";
      filter.frequency.value = note.freq;
      filter.Q.value = 0.9;
      source.connect(filter);
      filter.connect(gain);
      source.start(when, Math.random() * 0.4);
      source.stop(when + note.dur + 0.02);
      return;
    }

    const osc = ctx.createOscillator();
    osc.type = note.wave;
    osc.frequency.setValueAtTime(note.freq, when);
    if (note.glideTo) {
      osc.frequency.exponentialRampToValueAtTime(note.glideTo, when + note.dur);
    }
    osc.connect(gain);
    osc.start(when);
    osc.stop(when + note.dur + 0.02);
  }

  private noise(): AudioBuffer {
    if (!this.noiseBuffer) {
      const ctx = this.ctx!;
      this.noiseBuffer = ctx.createBuffer(1, ctx.sampleRate, ctx.sampleRate);
      const data = this.noiseBuffer.getChannelData(0);
      for (let i = 0; i < data.length; i++) {
        data[i] = Math.random() * 2 - 1;
      }
    }
    return this.noiseBuffer;
  }
}
