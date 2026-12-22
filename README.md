# Truco Paulista e Mineiro

**Truco Paulista e Truco Mineiro online grátis** — jogue no navegador ou no terminal, contra a CPU, por convite com amigos ou na fila pública. Multiplayer P2P, chat em tempo real e animações. Construído em Go com Bubble Tea.

> 🎮 **Jogue agora:** [truco.jvguidi.com.br](https://truco.jvguidi.com.br) — sem cadastro, direto no navegador
>
> 🔒 **Privacidade:** sem cadastro, sem anúncios e sem rastreamento — [Política de Privacidade](docs/PRIVACY.md) ([site](https://truco.jvguidi.com.br/#privacidade) · [EN](https://truco.jvguidi.com.br/#privacy))

Monorepo for a Truco Paulista + Truco Mineiro implementation centered on a shared Go runtime. Paulista is the default variant everywhere; Mineiro is selected explicitly when a match or table is created.

The repository contains:

- A terminal client built with Bubble Tea and Lip Gloss.
- A browser client with Go HTTP API online sessions and a Go/WASM offline solo engine.
- A Wails desktop app (`desktop/wails`), the supported desktop direction for Windows and Linux.
- Native desktop shells for macOS (supported) plus deprecated Linux GTK and Windows WinUI clients.
- A C++ CPU strategy engine (`native/ai-engine`) linked into the Go runtime through CGO.
- A relay service for restrictive NAT and firewall scenarios.

The shared runtime in `internal/appcore` owns game rules, online session orchestration, snapshots, and event flow. Every non-TUI client integrates with that runtime directly or through a thin transport layer.

## Repository Layout

- `cmd/truco`: terminal client entrypoint.
- `cmd/truco-core-ffi`: C ABI bridge used by native desktop clients.
- `cmd/truco-relay`: HTTPS control plane + QUIC and TLS-over-TCP data plane relay service.
- `browser-edition/`: browser UI, Go HTTP API, and packaging script.
- `docs/`: parity and binary naming contracts.
- `internal/appcore`: runtime API, snapshots, and events.
- `internal/netp2p`: direct P2P transport and invite protocol.
- `internal/netrelay`: relay control-plane client.
- `internal/netquic`: QUIC helpers.
- `internal/truco`: game rules, deck model, and CPU behavior.
- `internal/ui`: Bubble Tea TUI implementation.
- `native/`: native desktop clients and the C++ AI engine (`native/ai-engine`).
- `desktop/wails`: Wails desktop app (Go adapter + TypeScript UI).
- `scripts/`: artifact validation, icon generation, and the relay TCP smoke test (`scripts/e2e-tcp-smoke`).

## Requirements

- Go 1.24+
- Node.js 20+ for the browser and Wails frontend builds
- A C++17 compiler (`g++` or `clang++`) with `make` and CGO enabled to get the C++ CPU engine (`libtruco_ai`). Builds with `CGO_ENABLED=0` (including cross-compiles) still work and fall back to the pure-Go CPU heuristic (`internal/truco/cpu_nocgo.go`). Always `make -C native/ai-engine` in the checkout first: the binding checks the library's ABI (`TRUCO_AI_ABI_VERSION`) and refuses a stale `libtruco_ai.so` instead of crashing.
- Platform-specific toolchains only when building native clients
- Wails CLI v2 only when building the Wails desktop app

With CGO enabled (the default on host builds), build the C++ AI engine once before any `go run`, `go build`, `go vet`, or `go test`, and again whenever `native/ai-engine` changes:

```bash
make -C native/ai-engine
```

## Main Commands

Run the terminal client:

```bash
go run ./cmd/truco
```

Build the terminal client for the current host:

```bash
make build
```

Build the relay binary for the current host:

```bash
make build-relay
```

Run tests:

```bash
go test ./...
```

Start the relay service:

```bash
make relay
```

Package the browser edition:

```bash
make browser
```

Run the packaged browser edition:

```bash
browser-edition/dist/truco-api
```

Then open `http://127.0.0.1:9090/`.

Validate generated artifacts and browser packaging:

```bash
make verify-artifacts
```

Build the shared macOS FFI library:

```bash
make ffi-macos
```

Build the shared Windows FFI library:

```bash
make ffi-windows
```

Build the Linux GTK client:

```bash
make linux-gtk
```

- Builds `bin/libtruco_core.so`
- Copies the library to `native/linux-gtk/lib/libtruco_core.so`
- Compiles the libadwaita client at `native/linux-gtk/target/release/truco-linux-gtk`

Build the Linux Flatpak bundle:

```bash
make flatpak-linux
```

Build the Wails desktop app (see [desktop/wails/README.md](desktop/wails/README.md)):

```bash
make wails-build            # host platform
make wails-build-linux      # linux/amd64
make wails-build-windows    # windows/amd64
make verify-wails           # typecheck, frontend tests, Go adapter tests, dry-run builds
```

## Binary Naming

All produced binaries follow [docs/BINARY_NAMING.md](docs/BINARY_NAMING.md).
Release checks live in [docs/RELEASE_CHECKLIST.md](docs/RELEASE_CHECKLIST.md).

## Multiplayer Overview

- Offline matches support 2 or 4 players with CPU seats, in either variant.
- Online play supports direct P2P and relay-backed invite sessions, plus public matchmaking in the browser edition (see below).
- The host picks the variant when creating the table; guests see it in the lobby and are dragged to the table when the host starts the match.
- Lobby features include chat, host transfer voting, and replacement invites.
- Clients reconnect automatically after transient network failures.
- If the host process disappears, the session can elect a new host and continue.
- Relay invites use transport version 2 and short-lived join tickets.

## Relay Service

The relay is intended for players behind restrictive NAT or firewall setups.

Run locally:

```bash
go run ./cmd/truco-relay
```

Environment variables:

- `TRUCO_RELAY_HTTP_ADDR`: control-plane HTTPS address. Default: `127.0.0.1:9443`
- `TRUCO_RELAY_QUIC_ADDR`: QUIC tunnel address. Default: `127.0.0.1:9444`
- `TRUCO_RELAY_TCP_ADDR`: TLS-over-TCP tunnel address, used as fallback when UDP is blocked. Default: `:9445`
- `TRUCO_RELAY_TLS_CERT_FILE`: TLS certificate path for production
- `TRUCO_RELAY_TLS_KEY_FILE`: TLS key path for production

Relay protocol notes:

- Online transport uses protocol version 2.
- Relay invites use short-lived `relay_join_ticket` values.
- Clients validate TLS 1.3 and may enforce SPKI pinning.
- The data plane dials QUIC first and falls back to TLS-over-TCP per connection; host and peer may use different transports in the same session. Relay responses advertise `tcp_addr` (additive; older relays omit it and clients derive `host:9445`).
- Smoke-test the TCP path against a running relay with `RELAY_URL=... RELAY_TCP_ADDR=... go run ./scripts/e2e-tcp-smoke`.
- Expired relay sessions, members, and tickets are cleaned up automatically.

Operational endpoints:

- `GET /healthz`
- `GET /metrics`

## Variants and Rules

Two rule sets share the same 40-card deck (no 8, 9, or 10), the same
ordinary card order (`3 > 2 > A > K > J > Q > 7 > 6 > 5 > 4`), best-of-three
tricks per hand, and a 12-point match target:

| Rule | Truco Paulista (default) | Truco Mineiro |
| --- | --- | --- |
| Manilhas | Dynamic: the rank after the vira (turn-up card), suit order ♣ > ♥ > ♠ > ♦ | Fixed, strongest first: 4♣ (zap) > 7♥ (copas) > A♠ (espadilha) > 7♦ (pica-fumo); no vira |
| Hand starts worth | 1 | 2 |
| Raise ladder | truco 3 → seis 6 → nove 9 → doze 12 | truco 4 → seis 6 → dez 10 → doze 12 |
| Special hand | Mão de 11 at 11 points: play it worth 3, or run and the opponents score 1 | Mão de 10 at 10 points: play it worth 4, or run and the opponents score 2 |
| Mão de Ferro | 11x11, blind cards, worth 1 | 10x10, blind cards, worth 2 |
| Calling truco in the special hand | At 11 points it is an automatic match defeat | Rejected with an error; no automatic defeat |
| CPU opponent | C++ engine when built (`libtruco_ai`), pure-Go heuristic otherwise | Pure-Go heuristic (the C++ engine assumes paulista vira/ladder and is bypassed) |

Rule decisions worth knowing:

- The mineiro ladder `4-6-10-12` follows the Copag variant of Truco
  Mineiro (some houses play `4-8-10-12` or stop at dez; this repo does
  not offer those as options).
- In Mão de 10 / Mão de Ferro (mineiro) no raises are allowed; asking
  for truco there returns an error and the hand continues — unlike
  paulista at 11, it never ends the match automatically.
- Refusing a raise awards the previous rung of the ladder, in both
  variants.

## How to Play

- **Local / vs CPU** — Browser: pick Paulista or Mineiro in the setup
  selector, then start a solo match (2 or 4 players). TUI: choose
  Offline and answer the variant prompt (`Enter`/`1` paulista, `2`
  mineiro).
- **Invite friends** — Browser or TUI: create a host table (choosing
  the variant), share the invite key/link, and start when the lobby is
  full; every lobby member is taken to the table automatically. Guests
  see the table's variant in the lobby before the match starts.
- **Public matchmaking (browser only)** — Open the **Jogar Público /
  Play Public** tab, pick variant and format (1x1 or 2x2), and join the
  queue. When enough players are waiting for the same variant+format,
  the table is created and the match starts on its own. In 2x2 the
  partnerships follow arrival order (1st+2nd vs 3rd+4th).
- **Tutorial** — The browser edition has a bilingual "How to play /
  Como jogar" tutorial covering both variants (also reachable via
  `#how-to-play` / `#como-jogar`).

### Public matchmaking behavior and limits

- Queues are per (variant, table size), FIFO, and held **in memory by
  the `httpapi` process** — restarting it drops everyone waiting.
  There is no rating, no persistent identity, and no cross-server queue.
- Waiting is heartbeat-based: the waiting screen polls about once a
  second; an entry that stops polling for 30s (closed or hidden tab)
  expires and is never paired as a ghost.
- After 90s of waiting (soft timeout) the UI offers fallbacks — keep
  waiting, play the CPU, or create an invite table. The entry itself
  stays queued until the player leaves or stops polling.
- Join rate limits: 12 joins/minute per browser session and
  120/minute per IP (idempotent re-joins and extends don't count);
  each (variant, size) queue holds at most 64 waiting players.
- Pairing reuses the normal invite-table path internally (first in
  line hosts, the rest join as guests, host starts immediately), so
  chat, host transfer, replacement invites, reconnect, and failover
  behave exactly as in invite matches.

## Client Support by Variant

| Client | Paulista | Mineiro | Public queue |
| --- | --- | --- | --- |
| Browser (`browser-edition/`) | Full | Full (selector, table UI, tutorial) | Yes |
| TUI (`cmd/truco`) | Full | Full (variant prompt offline/host, lobby shows variant, table renders fixed manilhas / mão de dez) | No |
| Wails desktop (`desktop/wails`) | Full | Not exposed: no selector, paulista labels/ladder; additive variant fields are ignored, so it does not break, but mineiro tables are not a supported flow there | No |
| macOS native (`native/macos`) | Full | Not exposed: no selector; decodes the additive fields, but vira/manilha and winning-card highlight assume paulista | No |
| Linux GTK / Windows WinUI (deprecated) | Legacy | Not exposed; same additive-field tolerance as macOS | No |

## Compatibility

Variant support is **additive only**: `variant` on the
`new_offline_game` / `create_host_session` payloads, `variant` on the
snapshot bundle and lobby, `Variant` on the match snapshot, and
`variant` in the P2P lobby/game-start messages. Absence always means
paulista, unknown values are rejected, and older clients simply ignore
the new fields. There is **no bump** of `core_api_version`,
`protocol_version`, or `snapshot_schema_version`. The special-hand
snapshot fields keep their historical names (`IsMaoDeOnze`,
`MaoDeOnzeTeam`, `MaoDeOnzePending`) in both variants — clients must
label them from the variant (Mão de 11 vs Mão de 10).

## Controls in the TUI Match

- `1`, `2`, `3`: play a card
- `t`: ask or raise truco
- `a`: accept
- `r`: refuse
- `tab`: cycle `mesa`, `chat`, and `log`
- `enter`: send chat while focused on the chat tab
- `q`: leave the match

Online chat commands:

- `/host <slot>`: vote to transfer host ownership
- `/invite <slot>`: mint a replacement invite for a disconnected provisional CPU seat

## Documentation Index

- `docs/PARITY.md`: behavior contract for browser and native clients
- `docs/BINARY_NAMING.md`: artifact naming and output locations
- `docs/RELEASE_CHECKLIST.md`: pre-release validation and smoke checks
- `browser-edition/README.md`: browser client workflow
- `desktop/wails/README.md`: Wails desktop app workflow
- `native/README.md`: native client overview
- `progress.md`: current project status

## FAQ

### Como jogar Truco Paulista ou Mineiro online?

Acesse [truco.jvguidi.com.br](https://truco.jvguidi.com.br) no navegador. Escolha a variante (Paulista ou Mineiro) e jogue contra a CPU, crie uma sala multiplayer e compartilhe o link com amigos, ou entre na fila da aba Jogar Público. Não precisa de cadastro.

### Preciso instalar algo para jogar?

Não. O jogo roda direto no navegador. Para a versão terminal, instale Go 1.24+ e um compilador C++, rode `make -C native/ai-engine` e depois `go run ./cmd/truco`.

### O jogo tem multiplayer?

Sim, nas duas variantes. O jogo suporta multiplayer P2P (ponto a ponto) direto entre jogadores por convite, fila pública de matchmaking no navegador, e um relay service para contornar NAT restritivo ou firewalls.

### Quais as regras implementadas?

Baralho de 40 cartas (sem 8, 9 e 10) e meta de 12 pontos nas duas variantes. Paulista: manilha dinâmica do vira, mão vale 1, escala 1→3→6→9→12, mão de 11. Mineiro: manilhas fixas 4♣ > 7♥ > A♠ > 7♦ sem vira, mão vale 2, escala 2→4→6→10→12, mão de 10. Veja a tabela comparativa em [Variants and Rules](#variants-and-rules).

### Tem versão para desktop?

Sim. Há o app desktop em Wails (Windows e Linux) e o cliente nativo para macOS; os clientes Linux GTK e Windows WinUI estão descontinuados. Veja a seção [Main Commands](#main-commands) para instruções de build de cada plataforma.

## Licença

Este projeto é licenciado sob a **GNU Affero General Public License v3.0**
(`AGPL-3.0-only`, sem cláusula "or later") — veja o arquivo [LICENSE](LICENSE).

Em resumo: você pode usar, estudar, modificar e redistribuir o código,
inclusive comercialmente, desde que versões modificadas distribuídas ou
oferecidas pela rede publiquem o código-fonte correspondente sob a mesma
licença.

O detentor dos direitos autorais reserva o direito de licenciar o projeto
sob outros termos (por exemplo, uma exceção comercial ou build para lojas
de aplicativos) mediante acordo separado. Contribuições externas são
aceitas sob o [CLA](CLA.md) descrito em [CONTRIBUTING.md](CONTRIBUTING.md).

Componentes de terceiros e suas licenças estão listados em [NOTICE](NOTICE).
