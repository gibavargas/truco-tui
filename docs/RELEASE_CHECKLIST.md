# Release Checklist

Use this checklist before cutting a release or sharing build artifacts outside local development.

## Validation

- Run `make -C native/ai-engine` (the CGO runtime links `libtruco_ai`; `CGO_ENABLED=0` builds use the Go fallback). A stale library is rejected: link error for pre-guard libs, or `TestCppEngineABIMatches` fails / a startup warning + Go heuristic when `TRUCO_AI_ABI_VERSION` or `sizeof(TrucoAIState)` differ.
- Run `go mod verify`
- Run `go vet ./...`
- Run `go test ./...`
- Run `staticcheck ./...`
- Run `make browser`
- Run `make verify-wails`
- Run `make verify-artifacts`
- For Linux native work, run `cargo test --manifest-path native/linux-gtk/Cargo.toml`

## Artifacts

- Host TUI: `make build`
- Host relay binary: `make build-relay`
- Browser bundle: `make browser`
- Host Wails desktop: `make wails-build`
- Linux Wails desktop: `make wails-build-linux`
- Windows Wails desktop: `make wails-build-windows`
- macOS FFI: `make ffi-macos`
- Linux FFI and GTK app: `make linux-gtk`
- Windows FFI: `make ffi-windows`
- Windows WinUI portable bundle: `native\windows-winui\build-portable.bat`

## Output Review

- Confirm TUI and GUI artifact names follow `docs/BINARY_NAMING.md`
- Confirm `browser-edition/dist` contains the static web bundle, `assets/truco.<hash>.wasm`, matching `assets/wasm_exec.<hash>.js`, plus the compiled `truco-api` binary
- Confirm generated build output is not being treated as source-of-truth
- Confirm browser and native adapters still consume the runtime contract from `docs/PARITY.md`
- Confirm the WinUI bundle contains `truco-core-ffi.dll` plus `libgcc_s_seh-1.dll`, `libstdc++-6.dll`, and `libwinpthread-1.dll`
- Confirm Wails frontend assets rebuild cleanly from `desktop/wails/frontend/src`

## Smoke Tests

- Offline 2-player match starts and reaches live gameplay with the API unavailable (WASM path)
- Offline 4-player match starts and reaches live gameplay with the API unavailable (WASM path)
- Offline mineiro match (browser and TUI) shows fixed manilhas, no vira, stake 2, and the 4-6-10-12 ladder
- Mineiro host table: guest sees the variant in the lobby and is dragged to the table on start
- Browser public queue pairs a 1x1 and a 2x2 table per variant and starts automatically; leaving and the 90s soft-timeout fallbacks work
- Browser How to play tutorial opens in pt-BR and en-US and covers both variants
- Offline matches can be finished and reset back to `idle` without stale busy state
- Host/join direct online session works through lobby, match start, gameplay, and leave/reset
- Relay-backed session creation and join work through lobby, match start, gameplay, and leave/reset
- Relay TCP fallback works with UDP blocked: run `RELAY_URL=... RELAY_TCP_ADDR=... go run ./scripts/e2e-tcp-smoke` against the real relay binary
- Chat works in lobby and match
- Host transfer vote works and updates visible host ownership
- Replacement invite flow works after a real disconnect and replacement join
- Disconnect/reconnect or failover surfaces visible recovery messaging instead of a silent stall
- Leaving or resetting a session returns to `idle`
- WinUI diagnostics opens, shows core/protocol/schema versions, can force a CPU tick, and keeps replacement invite keys copyable
- Wails desktop window launches with the expected icon, title, and minimum size
- Wails game layout is visually balanced at `1280px` width, a standard desktop window, and a larger monitor
- Wails setup, lobby, and game screens keep network status accessible without diagnostics being mandatory

## Version Touchpoints

- Verify runtime contract compatibility via `TrucoCoreVersionsJSON`
- If `SnapshotBundle`/`truco.Snapshot` changed incompatibly, bump `snapshot_schema_version`, rebuild every FFI artifact, and confirm native clients reject stale runtimes (additive optional fields such as `variant`/`Variant`, absent = paulista, do not bump)
- Verify relay protocol version stays aligned with invite/session code
- Record any public runtime contract changes in `docs/PARITY.md`
