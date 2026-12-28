import type { GameVariant, LocaleCode, SeriesSnapshot } from "./types";

export interface MatchShareSummary {
  locale: LocaleCode;
  youWon: boolean;
  usScore: number;
  themScore: number;
  variant: GameVariant;
  numPlayers: number;
  isMaoDeFerro?: boolean;
  series?: SeriesSnapshot;
}

export function buildMatchShareText(s: MatchShareSummary): string {
  const en = s.locale === "en-US";
  const variantLabel = s.variant === "mineiro" ? "Mineiro" : "Paulista";
  const format = s.numPlayers === 4 ? "2x2" : "1x1";
  const outcome = s.youWon
    ? (en ? "Victory" : "Vitória")
    : (en ? "Close match" : "Partida apertada");
  const extras: string[] = [];
  if (s.usScore === 12 && s.themScore === 0) extras.push(en ? "Shutout!" : "De lavada!");
  if (s.usScore === 12 && s.themScore === 11) extras.push(en ? "Clutch finish!" : "Na última mão!");
  if (s.isMaoDeFerro) extras.push("Mão de Ferro");
  if (s.series && s.series.matches_played > 1) {
    extras.push(en ? `Series ${s.series.team0_wins}×${s.series.team1_wins}` : `Série ${s.series.team0_wins}×${s.series.team1_wins}`);
  }
  const suffix = extras.length > 0 ? ` — ${extras.join(" · ")}` : "";
  const cta = en
    ? "Play free at https://truco.jvguidi.com.br"
    : "Jogue grátis em https://truco.jvguidi.com.br";
  return `♣ Truco ${variantLabel} (${format}) — ${outcome}: ${s.usScore}×${s.themScore}${suffix}\n${cta}`;
}

export function drawMatchShareCanvas(s: MatchShareSummary): HTMLCanvasElement {
  const canvas = document.createElement("canvas");
  canvas.width = 1200;
  canvas.height = 630;
  const ctx = canvas.getContext("2d");
  if (!ctx) return canvas;

  const en = s.locale === "en-US";
  const variantLabel = s.variant === "mineiro" ? "Truco Mineiro" : "Truco Paulista";
  const format = s.numPlayers === 4 ? "2×2" : "1×1";

  // Cream / Emerald / Gold palette matching the game UI
  ctx.fillStyle = "#123f30";
  ctx.fillRect(0, 0, 1200, 630);

  // Subtle inner card frame
  ctx.fillStyle = "#184f3c";
  ctx.fillRect(42, 42, 1116, 546);
  ctx.strokeStyle = "#c69a43";
  ctx.lineWidth = 4;
  ctx.strokeRect(42, 42, 1116, 546);

  // Header brand
  ctx.fillStyle = "#f8f4ec";
  ctx.font = "bold 46px Georgia, serif";
  ctx.textAlign = "left";
  ctx.fillText("♣ truco.", 92, 120);

  ctx.fillStyle = "#e6cfa0";
  ctx.font = "600 28px sans-serif";
  ctx.textAlign = "right";
  ctx.fillText(`${variantLabel} · ${format}`, 1108, 116);

  // Result headline
  ctx.fillStyle = s.youWon ? "#f3d280" : "#f8f4ec";
  ctx.font = "bold 76px Georgia, serif";
  ctx.textAlign = "center";
  ctx.fillText(s.youWon ? (en ? "VICTORY!" : "VITÓRIA!") : (en ? "GOOD GAME!" : "BOA PARTIDA!"), 600, 240);

  // Scoreboard
  ctx.fillStyle = "#f8f4ec";
  ctx.font = "bold 124px Georgia, serif";
  ctx.fillText(`${s.usScore}  ×  ${s.themScore}`, 600, 390);

  ctx.fillStyle = "#d5e3dc";
  ctx.font = "600 26px sans-serif";
  ctx.fillText(en ? "US                                    THEM" : "NÓS                                   ELES", 600, 442);

  // Highlight tag / Series
  const tags: string[] = [];
  if (s.usScore === 12 && s.themScore === 0) tags.push(en ? "SHUTOUT" : "DE LAVADA");
  if (s.isMaoDeFerro) tags.push("MÃO DE FERRO");
  if (s.series && s.series.matches_played > 1) {
    tags.push(en ? `SERIES ${s.series.team0_wins}×${s.series.team1_wins}` : `SÉRIE ${s.series.team0_wins}×${s.series.team1_wins}`);
  }
  if (tags.length > 0) {
    ctx.fillStyle = "#c69a43";
    ctx.font = "bold 26px sans-serif";
    ctx.fillText(tags.join("  •  "), 600, 502);
  }

  // Footer URL
  ctx.fillStyle = "#e6cfa0";
  ctx.font = "500 26px sans-serif";
  ctx.fillText("truco.jvguidi.com.br", 600, 556);

  return canvas;
}

export async function shareMatchCard(s: MatchShareSummary): Promise<"shared" | "downloaded" | "copied"> {
  const text = buildMatchShareText(s);
  const canvas = drawMatchShareCanvas(s);
  const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, "image/png"));

  if (blob && typeof File !== "undefined" && typeof navigator !== "undefined" && navigator.share) {
    const file = new File([blob], "truco-resultado.png", { type: "image/png" });
    const canShareFiles = typeof navigator.canShare === "function" && navigator.canShare({ files: [file] });
    if (canShareFiles) {
      try {
        await navigator.share({ title: "Truco", text, files: [file] });
        return "shared";
      } catch {
        // User canceled or platform refused; fall through to download/copy.
      }
    }
  }

  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
    }
  } catch {
    // ignore clipboard errors
  }

  if (blob && typeof URL !== "undefined") {
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = "truco-resultado.png";
    document.body.appendChild(a);
    a.click();
    a.remove();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
    return "downloaded";
  }

  return "copied";
}
