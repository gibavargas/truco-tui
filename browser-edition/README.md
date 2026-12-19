# Browser Edition

The browser client is a TypeScript single-page app. Online sessions use the Go HTTP API; solo matches run through the same shared Go rules/CPU engine compiled to WebAssembly, so they remain playable when the API is unavailable. It is the fullest client: both variants (Paulista and Mineiro), the bilingual How to play tutorial, invite tables, and public matchmaking. The API delegates game and online session behavior to `internal/appcore`, so browser behavior stays aligned with the TUI and native clients while the packaged build runs without PHP.

## Structure

- `cmd/httpapi`: local API server used by online browser sessions
- `cmd/truco-wasm`: js/wasm bridge for offline solo rules, CPU turns, and snapshots
- `web/`: editable TypeScript and CSS frontend source
- `public/`: static icons copied into the packaged app
- `dist/`: packaged output produced by the browser build script
- `scripts/build-web.sh`: packaging script

## Requirements

- Go 1.24+
- Node.js 20+
- A modern browser

## Local Development

Install browser dependencies once:

```bash
npm install --prefix browser-edition
```

Build the browser app:

```bash
npm run build --prefix browser-edition
```

Then start the Go server:

```bash
go run ./browser-edition/cmd/httpapi
```

Open:

```text
http://127.0.0.1:9090/
```

## Packaged Build

Build the distributable browser edition:

```bash
make browser
```

This script:

- compiles the Go API into `browser-edition/dist/truco-api`
- compiles `cmd/truco-wasm` into `browser-edition/dist/assets/truco.<hash>.wasm`
- copies Go's matching `wasm_exec.<hash>.js` runtime into `browser-edition/dist/assets/`
- bundles the TypeScript frontend into `browser-edition/dist/`
- copies static icons into `browser-edition/dist/`
- validates the expected static layout plus the compiled API binary and WASM assets

Run the packaged output with:

```bash
browser-edition/dist/truco-api
```

Then open:

```text
http://127.0.0.1:9090/
```

## API Behavior

The browser frontend uses session-scoped POST endpoints under `/api/<action>`. The server creates an in-memory runtime per browser session and returns snapshot bundles plus drained events as needed.

Non-OK responses also include `error_code` so the browser adapter can distinguish transport failures from runtime failures without parsing localized text.

Notable actions include:

- `createSession`
- `setLocale`
- `startGame` (accepts `variant`: `"paulista"` default, or `"mineiro"`)
- `startOnlineHost` (accepts `variant`, same values)
- `joinOnline`
- `startOnlineMatch`
- `joinPublicQueue` / `publicQueueStatus` / `leavePublicQueue` (public matchmaking)
- `sendChat`
- `sendHostVote`
- `requestReplacementInvite`
- `pullOnlineEvents`

An unknown `variant` value is rejected with `invalid_variant`; omitting
it means paulista, so older clients keep working unchanged. The offline solo
bridge (`cmd/truco-wasm`) reads the same `startGame` fields and reports the
same errors, so the variant selector works without the API.

## Variants, Tutorial, and Public Matchmaking

- The setup screens have a Paulista/Mineiro selector that applies to
  solo matches, invite tables, and the public queue. The table UI
  follows the match variant (vira + dynamic manilha and the 1-3-6-9-12
  ladder in paulista; fixed manilhas 4♣ > 7♥ > A♠ > 7♦, no vira, and
  the 2-4-6-10-12 ladder in mineiro). Guests see the variant in the
  lobby and are dragged to the table when the host starts.
- "How to play / Como jogar" opens a bilingual tutorial covering both
  variants; it is also reachable via `#how-to-play` / `#como-jogar`.
- The **Jogar Público / Play Public** tab joins a per-(variant,
  table-size) FIFO queue held in memory by this process. 1x1 pairs 2
  players, 2x2 pairs 4 (partnerships by arrival order: 1st+2nd vs
  3rd+4th); when the table fills, the first in line hosts a normal
  invite table internally, the others join as guests, and the match
  starts immediately.
- Waiting is heartbeat-based: `publicQueueStatus` polls (about 1/s
  from the waiting screen) refresh the entry; 30s without a poll
  expires it. After 90s waiting, the status reports the soft timeout
  and the UI offers fallbacks (keep waiting, CPU, invite table) while
  the entry stays queued. Join rate limits are 12/minute per session
  and 120/minute per IP; each queue holds at most 64 waiting players.
- Limits: the queue is in-process memory only (a restart drops it),
  with no rating, persistent identity, or cross-server pairing.

## Notes

- `dist/` is generated output and can be rebuilt at any time from `web/`, `public/`, and `cmd/httpapi`.
- `make verify-browser-dist` validates the generated `dist/` tree without rebuilding it.
- Browser parity expectations are defined in `docs/PARITY.md`.
