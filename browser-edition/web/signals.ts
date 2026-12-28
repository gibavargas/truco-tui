import type { LocaleCode, PartnerSignalId } from "./types";

export interface PartnerSignalDef {
  id: PartnerSignalId;
  icon: string;
  labelPt: string;
  labelEn: string;
  hintPt: string;
  hintEn: string;
}

export const PARTNER_SIGNALS: readonly PartnerSignalDef[] = [
  { id: "zap", icon: "😉", labelPt: "Zap (4♣)", labelEn: "Zap (4♣)", hintPt: "Piscadinha", hintEn: "Wink" },
  { id: "copas", icon: "🤨", labelPt: "Copas (7♥)", labelEn: "Hearts (7♥)", hintPt: "Sobrancelha", hintEn: "Eyebrow" },
  { id: "espadilha", icon: "😗", labelPt: "Espadilha (A♠)", labelEn: "Spades (A♠)", hintPt: "Bico", hintEn: "Lip curl" },
  { id: "picafumo", icon: "😛", labelPt: "Pica-fumo (7♦)", labelEn: "Diamonds (7♦)", hintPt: "Língua", hintEn: "Tongue" },
  { id: "liso", icon: "😑", labelPt: "Liso", labelEn: "Weak hand", hintPt: "Olho fechado", hintEn: "Blink shut" },
];

export function findSignalDef(id: string): PartnerSignalDef | undefined {
  return PARTNER_SIGNALS.find((s) => s.id === id);
}

export function signalBadgeLabel(signal: string, caught: boolean, locale: LocaleCode): string {
  const en = locale === "en-US";
  if (signal === "caught") {
    return en ? "👀 Signal spotted!" : "👀 Sinal flagrado!";
  }
  const def = findSignalDef(signal);
  if (!def) {
    return caught ? (en ? "👀 Spotted!" : "👀 Flagrado!") : "";
  }
  const base = `${def.icon} ${en ? def.labelEn : def.labelPt}`;
  if (caught) {
    return en ? `${base} (spotted!)` : `${base} (flagrado!)`;
  }
  return base;
}

export function renderSignalPopover(open: boolean, locale: LocaleCode, disabled: boolean): string {
  if (!open) return "";
  const en = locale === "en-US";
  const items = PARTNER_SIGNALS.map((sig) => {
    const label = en ? sig.labelEn : sig.labelPt;
    const hint = en ? sig.hintEn : sig.hintPt;
    return `
      <button
        type="button"
        class="signal-option"
        data-send-signal="${sig.id}"
        ${disabled ? "disabled" : ""}
        title="${hint}"
      >
        <span class="signal-option-icon" aria-hidden="true">${sig.icon}</span>
        <span class="signal-option-text">
          <strong>${label}</strong>
          <small>${hint}</small>
        </span>
      </button>
    `;
  }).join("");
  return `
    <div class="signal-popover" role="menu" aria-label="${en ? "Partner signals" : "Sinais de parceiro"}">
      <p class="signal-popover-note">${en ? "28% chance opponents spot it (55% on repeat)" : "28% de chance de flagra (55% se repetir)"}</p>
      <div class="signal-popover-grid">${items}</div>
    </div>
  `;
}
