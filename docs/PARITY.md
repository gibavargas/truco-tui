# Client Parity Contract

`internal/appcore` is the authoritative contract for every adapter layer in this repository. Browser and native clients must render `SnapshotBundle`, dispatch `AppIntent`, and react to `AppEvent` without re-implementing game rules, lobby policy, turn ownership, or online session behavior locally.

## Runtime Contract

- `core_api_version`: `1`
- `protocol_version`: `2`
- `snapshot_schema_version`: `2`
- Supported locales: `pt-BR`, `en-US`
- Supported desired roles: `auto`, `partner`, `opponent`
- Supported variants: `paulista` (default), `mineiro` — see "Variants" below
- Supported modes:
  - `idle`
  - `host_lobby`
  - `client_lobby`
  - `offline_match`
  - `host_match`
  - `client_match`
- Supported intents:
  - `set_locale`
  - `new_offline_game`
  - `new_hand`
  - `create_host_session`
  - `join_session`
  - `start_hosted_match`
  - `game_action`
  - `tick`
  - `send_chat`
  - `vote_host`
  - `request_replacement_invite`
  - `request_rematch` (aditivo)
  - `send_signal` (aditivo, 2x2)
  - `close_session`
- Stable event kinds that adapters must understand:
  - `chat`
  - `client_joined`
  - `error`
  - `failover_promoted`
  - `failover_rejoined`
  - `host_created`
  - `lobby_updated`
  - `locale_changed`
  - `match_started`
  - `match_updated`
  - `partner_signal` (aditivo, 2x2)
  - `rematch_updated` (aditivo)
  - `replacement_invite`
  - `session_closed`
  - `session_ready`
  - `system`

Clients must tolerate additive JSON fields in snapshots and events. Clients must not assume event queues are replayable after they have been drained by the adapter.
Any breaking change to the runtime JSON contract must bump `snapshot_schema_version` and the native adapters' required schema constant in the same change, so stale FFI libraries fail fast instead of rendering partial state. Additive optional fields whose absence preserves the old meaning (the variant fields below are the example) do not bump any version: old clients ignore them and keep their original behavior.

## Variants (Paulista / Mineiro)

- `new_offline_game` and `create_host_session` payloads accept an
  optional `variant` field (`"paulista"` | `"mineiro"`); absence means
  paulista and unknown values are rejected. The host's choice is fixed
  for the table; guests cannot change it.
- The variant is reported additively as `variant` on `SnapshotBundle`
  and `LobbySnapshot`, `Variant` on the match snapshot
  (`truco.Snapshot`), and `variant` in the P2P join/lobby/game-start
  messages, so a guest knows the rule set already in the lobby. No
  `core_api_version`, `protocol_version`, or `snapshot_schema_version`
  bump accompanies these fields.
- Mineiro: fixed manilhas 4♣ > 7♥ > A♠ > 7♦, no vira
  (`CurrentHand.Vira`/`Manilha` are empty), hand worth 2, ladder
  truco 4 → seis 6 → dez 10 → doze 12 (Copag variant), Mão de 10
  (play 4 / run 2), Mão de Ferro at 10x10 worth 2. Paulista keeps the
  vira/dynamic manilha, hand worth 1, ladder 3-6-9-12, Mão de 11
  (play 3 / run 1), Ferro at 11x11 worth 1.
- The special-hand fields keep their historical names in both
  variants (`IsMaoDeOnze`, `MaoDeOnzeTeam`, `MaoDeOnzePending`);
  adapters must label them from the variant, never from the field name.
- Calling truco at the threshold: paulista at 11 points is an
  automatic match defeat; mineiro Mão de 10/Ferro rejects the call
  with an error and play continues. Adapters must not hard-code either
  behavior — surface the runtime result.
- The mineiro CPU uses the pure-Go heuristic; the C++ engine assumes
  paulista and is bypassed for mineiro matches.
- Public matchmaking is **not** part of this runtime contract: it
  lives in the browser HTTP API (`joinPublicQueue` /
  `publicQueueStatus` / `leavePublicQueue` in
  `browser-edition/cmd/httpapi`) and pairs players into ordinary
  invite tables. Other adapters get no queue intent and must not
  invent one.
- Client state: browser and TUI expose both variants fully. Wails,
  macOS, and the deprecated GTK/WinUI shells do not expose a selector
  and render paulista labels/ladder; they tolerate the additive fields
  (no breakage) but mineiro tables are not a supported flow there.

## Snapshot and Error Rules

- `SnapshotBundle` is the rendering contract. Clients should prefer `bundle.ui.actions` and `bundle.ui.lobby_slots` over recomputing actions or affordances from raw match/lobby data.
- `bundle.connection.last_error` is the canonical runtime error surface for adapter-driven failures.
- The browser HTTP API must return `error_code` alongside `error` for non-OK responses. Native clients should surface the runtime error `code` and `message` from FFI responses.
- `close_session` must always return the runtime to `idle`, clear `match` and `lobby`, and emit `session_closed`.

## User Journeys

### Offline 2-player and 4-player setup

- Locale selection is available before starting the game.
- Offline setup accepts player name, player count, and (where exposed) variant.
- Starting an offline match must transition from `idle` to `offline_match`.
- Starting a match emits `match_updated` and `session_ready`.
- The local player remains seat `0`; other seats may be CPU-controlled.

### Host flow

- Host setup accepts player name, player count, optional `variant`, optional `relay_url`, optional `coordinator_url` / `tailnet_control_url`, and optional transport selection (`auto`, `tcp_tls`, `relay_quic_v2`, `tailnet_tsnet_v1`) if exposed by the client.
- `RuntimeConfig` accepts `app_data_dir`, `coordinator_url`, and `tailnet_control_url` for persistent tailnet state and coordinator defaults.
- Starting a host session transitions to `host_lobby`, returns a visible invite key, and emits `host_created` and `lobby_updated`.
- The host can start the match only when runtime preconditions are satisfied.
- Starting the hosted match transitions to `host_match`, emits `match_started`, and updates the match snapshot for all adapters.

### Join flow

- Join setup accepts invite key, player name, and desired role.
- Joining a valid session transitions to `client_lobby` first and later to `client_match` when match state arrives.
- The assigned seat, current host seat, connectivity map, and lobby slots come from the runtime; adapters must not infer them independently.

### Relay flow

- Relay-backed invites must use protocol version `2`.
- Join failures caused by invalid relay URL, bad tickets, expired tickets, auth failures, or incompatible protocol must surface a structured runtime error.
- Relay and direct sessions share the same runtime modes, lobby shape, and event categories.
- The relay data plane dials QUIC first and falls back to TLS-over-TCP per connection when UDP is unavailable; host and peer may use different transports in the same session. Relay responses advertise `tcp_addr` (additive; absent on older relays, in which case clients derive `host:9445` for the default `9444` QUIC port).

### Chat, host transfer, and replacement invites

- Chat is available in online lobbies and online matches, subject to `internal/chatguard` moderation and rate limiting.
- Offline chat is local-only, still uses the `chat` event category, and powers 4-player CPU Partner Q&A signaling (`HandlePartnerChat` / `GenerateCPUQuestion`) in both offline and host matches with a CPU partner.
- Host transfer uses `vote_host` and runtime-derived `can_vote_host` affordances from `bundle.ui.lobby_slots`.
- Replacement invites use `request_replacement_invite`, must respect host/disconnect preconditions (`localIsTableHost && lobby.Started && slot.IsOccupied && !slot.IsLocal && !slot.IsConnected`), and emit `replacement_invite` when minted successfully.

### Match actions

- Clients must gate actions using `bundle.ui.actions`:
  - `play` (with optional `face_down: true`) only when `can_play_card` is true; `face_down: true` is gated by `can_play_face_down` (`round >= 2 && !IsMaoDeFerro`)
  - `truco` only when `can_ask_or_raise` is true (note: in paulista, asking Truco when at 11 points resolves as automatic match defeat; in mineiro Mão de 10/Ferro the call is rejected with an error)
  - `accept` only when `can_accept` is true (handles both Truco raises and Mão de Onze accept)
  - `refuse` only when `can_refuse` is true (handles both Truco folds and Mão de Onze decline)
  - `new_hand` only when `can_new_hand` is true (`!MatchFinished` in offline/host matches)
  - leave/close only when `can_close_session` is true
- In the 4-player special hand (`IsMaoDeOnze && !IsMaoDeFerro`; Mão de 11 paulista / Mão de 10 mineiro), the runtime reveals the teammate's `Hand` to the deciding team so both players' cards can be viewed before accepting or refusing.
- In Mão de Ferro (`IsMaoDeFerro`), all players' `Hand` cards are masked to empty rank/suit (`""`) until played, and face-down plays are forbidden.
- Clients must not recompute response state from `PendingRaise*` or `MaoDeOnzePending` when `bundle.ui.actions` already answers that question.

### Disconnect, reconnect, and host failover

- Disconnect and reconnect status must surface through runtime events and `bundle.connection.last_error`.
- If the host disappears and failover succeeds:
  - promoted clients emit `failover_promoted` and move to `host_match`
  - rejoined clients emit `failover_rejoined` and return through `client_lobby` before resuming match updates
- If failover cannot proceed, the runtime emits `error` with a concrete code such as `failover_unavailable` or `failover_rejoin_failed`.

### Session close

- Resetting or leaving a session uses `close_session`.
- After `close_session`, all clients must render setup again from `idle` and must not reuse stale lobby or match data.

## Adapter Rules

- Browser HTTP API actions must map one-to-one to runtime intents or runtime snapshot/event retrieval.
- FFI adapters must preserve runtime JSON semantics: create runtime, dispatch intent, snapshot poll, event poll, versions query, and string cleanup.
- TUI remains the product reference for interaction quality, but parity for rules and session behavior is owned by `internal/appcore`, not by TUI-specific code.
