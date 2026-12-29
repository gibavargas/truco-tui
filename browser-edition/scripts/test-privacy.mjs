// Unit tests for web/privacy.ts renderPrivacy (pure string builder).
// Bundles the TS module with esbuild into a temp file, like the other
// script tests: no browser needed.
import assert from "node:assert/strict";
import { existsSync, mkdtempSync, readFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import * as esbuild from "esbuild";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const outfile = path.join(mkdtempSync(path.join(tmpdir(), "privacy-")), "privacy.mjs");
await esbuild.build({
  entryPoints: [path.join(__dirname, "..", "web", "privacy.ts")],
  bundle: true,
  format: "esm",
  outfile,
});
const { renderPrivacy } = await import(pathToFileURL(outfile).href);

const labels = { title: "Política de Privacidade", back: "Voltar" };
const pt = renderPrivacy("pt-BR", labels);
const en = renderPrivacy("en-US", { title: "Privacy Policy", back: "Back" });

// Both languages render all 8 sections, with the right lang attribute.
for (const html of [pt, en]) {
  assert.equal(html.match(/class="tut-section"/g)?.length, 8);
  assert.ok(!html.includes("<script"), "static policy must not embed scripts");
}
assert.ok(pt.includes('lang="pt-BR"'));
assert.ok(en.includes('lang="en"'));
assert.ok(pt.includes("1 · Quem opera o serviço"));
assert.ok(en.includes("1 · Who operates the service"));

// The language toggle reflects the active language.
assert.ok(pt.includes('data-privacy-lang="pt-BR" aria-pressed="true"'));
assert.ok(pt.includes('data-privacy-lang="en-US" aria-pressed="false"'));
assert.ok(en.includes('data-privacy-lang="en-US" aria-pressed="true"'));
assert.ok(en.includes('data-privacy-lang="pt-BR" aria-pressed="false"'));

// Access-log disclosure is present in both languages and describes both
// servers honestly: daily rotation kept up to 15 days on one, in-memory
// only until the machine restarts on the other, no visitor IP through the
// Cloudflare tunnel.
assert.ok(pt.includes("logs técnicos de acesso"));
assert.ok(pt.includes("15 dias"));
assert.ok(pt.includes("só em memória"));
assert.ok(pt.includes("máquina reinicia"));
assert.ok(en.includes("technical access logs"));
assert.ok(en.includes("15 days"));
assert.ok(en.includes("only in memory"));
assert.ok(en.includes("machine restarts"));
assert.ok(pt.includes("contadores agregados anônimos"));
assert.ok(en.includes("anonymous") && en.includes("aggregate counters"));

// The privacy policy enumerates the site's connections; webfonts must be
// self-hosted so no font CDN sees visitor IP/UA/referer.
const indexHtml = readFileSync(path.join(__dirname, "..", "web", "index.html"), "utf8");
assert.ok(!indexHtml.includes("fonts.googleapis.com"), "no Google Fonts stylesheet");
assert.ok(!indexHtml.includes("fonts.gstatic.com"), "no Google Fonts files");
for (const match of indexHtml.matchAll(/url\(\/(fonts\/[^)]+\.woff2)\)/g)) {
  assert.ok(
    existsSync(path.join(__dirname, "..", "public", match[1])),
    `self-hosted font present: ${match[1]}`,
  );
}

console.log("test-privacy: ok");
