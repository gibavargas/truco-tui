# AGENTS.md

## Repo Scope
- Primary app: Go terminal client in `cmd/truco`.
- Relay service: `cmd/truco-relay`.
- Shared native runtime: `cmd/truco-core-ffi`.
- Browser edition: Go HTTP API in `browser-edition/cmd/httpapi` plus the TypeScript static client in `browser-edition/web`.

## Preferred Commands
- Build the C++ AI engine first (required by every CGO-enabled Go build/test; `CGO_ENABLED=0` falls back to the Go heuristic): `make -C native/ai-engine`
- Run TUI: `make run` or `go run ./cmd/truco`
- Build host-platform TUI: `make build`
- Run relay locally: `make relay`
- Run tests (same scope as CI): `go test ./cmd/... ./browser-edition/... ./internal/... ./scripts/e2e-tcp-smoke/...`
- Web tests: `cd browser-edition && npm ci && npm test`
- Clean built artifacts: `make clean`

## Browser Edition
- Build distributable browser bundle: `make browser`
- Browser build script writes `browser-edition/dist`, compiles the Go API to `browser-edition/dist/truco-api`, and bundles the static browser assets there.
- After `make browser`, run locally with:
  - `browser-edition/dist/truco-api`
  - open `http://127.0.0.1:9090/`

## FFI / Native Clients
- Build macOS FFI library: `make ffi` or `make ffi-macos`
- Build Linux FFI library: `make ffi-linux`
- Build Linux GTK client end-to-end: `make linux-gtk`
- Linux GTK app expects `libtruco_core.so` and looks in `TRUCO_CORE_LIB`, `bin/libtruco_core.so`, `native/linux-gtk/lib/libtruco_core.so`, `lib/libtruco_core.so`, and next to the packaged executable
- Flatpak manifest: `native/linux-gtk/dev.truco.Native.yaml`
- Build Linux Flatpak locally: `make flatpak-linux`
- Build Windows FFI DLL: `make ffi-windows`
- Windows portable packaging uses `build-portable.bat`
  - x64 output: `bin/gui/winui/truco-gui-winui-windows-amd64-portable`
  - ARM64 fallback output: `bin/tui/truco-tui-core-windows-arm64-portable.exe`

## Artifact Conventions
- Follow `docs/BINARY_NAMING.md`: `truco-<type>-<client>-<platform>-<arch>[-<variant>]`
- TUI artifacts belong under `bin/tui`
- GUI artifacts belong under `bin/gui/<client>`
- Before rebuilding, check whether the expected artifact already exists and is fresh.

## CI Notes
- CI (`.github/workflows/ci.yml`, job `test`) runs `go mod verify`, then vet/test/staticcheck over `./cmd/... ./browser-edition/... ./internal/... ./scripts/e2e-tcp-smoke/...`, WASM vet/test for `cmd/truco-wasm`, web tests (`npm ci && npm test` in `browser-edition/`), `make browser`, and `make verify-artifacts`. Run the same commands locally before opening a PR.
- Linux native work should also run `cargo test --manifest-path native/linux-gtk/Cargo.toml` when Rust dependencies are available
- `staticcheck` is pinned in CI: install locally with `go install honnef.co/go/tools/cmd/staticcheck@2025.1.1` (not `@latest`)

## Regras do harness (agentes)
- `main` autodeploya pro site público https://truco.jvguidi.com.br — merge na main é deploy.
- Sempre branch nova + PR; nunca push direto na main; nunca commitar segredos.
- Merge por autoria: PR da Clotilde só mergeia com ok explícito do João; PR do Hermes a Clotilde revisa e mergeia se estiver bom; PR do Antigravity só com concordância Hermes + Clotilde no mesmo head, CI verde. Declare a autoria no corpo do PR (template).
- Regras de domínio do jogo moram em `internal/truco/` (`variant.go`, `game.go`, `rules.go`): qualquer mudança de regra (Paulista/Mineiro, manilha, aposta, empate) exige teste de domínio cobrindo a regra alterada — CI verde sem teste de regra já deixou regressão ir pro ar.
- Lógica web pura e testável fica em módulos próprios (`browser-edition/web/invite.ts`, `variant.ts`, `matchmaking.ts`) com teste node em `browser-edition/scripts/`; evite crescer `main.ts` sem extrair.
