//go:build js && wasm

// SPDX-License-Identifier: AGPL-3.0-only

// Command truco-wasm exposes the shared Go game engine to the browser.
// It deliberately imports only internal/truco: the desktop/runtime package
// pulls in terminal UI dependencies that are not available on js/wasm.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"syscall/js"
	"time"

	"truco-tui/internal/chatguard"
	"truco-tui/internal/truco"
)

type wasmEvent struct {
	Kind      string `json:"kind"`
	Sequence  int64  `json:"sequence"`
	Timestamp string `json:"timestamp"`
	Payload   any    `json:"payload,omitempty"`
}

type actionSnapshot struct {
	LocalPlayerID     int  `json:"local_player_id"`
	LocalTeam         int  `json:"local_team"`
	CanPlayCard       bool `json:"can_play_card"`
	CanPlayFaceDown   bool `json:"can_play_face_down"`
	CanAskOrRaise     bool `json:"can_ask_or_raise"`
	MustRespond       bool `json:"must_respond"`
	CanAccept         bool `json:"can_accept"`
	CanRefuse         bool `json:"can_refuse"`
	CanNewHand        bool `json:"can_new_hand"`
	CanSendSignal     bool `json:"can_send_signal,omitempty"`
	CanRequestRematch bool `json:"can_request_rematch,omitempty"`
	CanCloseSession   bool `json:"can_close_session"`
}

type seriesSnapshot struct {
	Team0Wins     int   `json:"team0_wins"`
	Team1Wins     int   `json:"team1_wins"`
	MatchesPlayed int   `json:"matches_played"`
	TargetWins    int   `json:"target_wins"`
	RematchVotes  []int `json:"rematch_votes,omitempty"`
	RematchNeeded int   `json:"rematch_needed,omitempty"`
}

type wasmBundle struct {
	Versions struct {
		CoreAPIVersion  int `json:"core_api_version"`
		ProtocolVersion int `json:"protocol_version"`
		SnapshotSchema  int `json:"snapshot_schema_version"`
	} `json:"versions"`
	Mode    string          `json:"mode"`
	Locale  string          `json:"locale"`
	Variant string          `json:"variant,omitempty"`
	Match   *truco.Snapshot `json:"match,omitempty"`
	Series  *seriesSnapshot `json:"series,omitempty"`
	UI      struct {
		Actions actionSnapshot `json:"actions"`
	} `json:"ui"`
	Connection struct {
		Status       string `json:"status"`
		IsOnline     bool   `json:"is_online"`
		IsHost       bool   `json:"is_host"`
		LastEventSeq int64  `json:"last_event_sequence"`
	} `json:"connection"`
	Diagnostics struct {
		EventBacklog int `json:"event_backlog"`
	} `json:"diagnostics"`
}

type wasmResult struct {
	OK            bool        `json:"ok"`
	Error         string      `json:"error,omitempty"`
	Code          string      `json:"error_code,omitempty"`
	Bundle        wasmBundle  `json:"bundle"`
	Events        []wasmEvent `json:"events,omitempty"`
	SessionClosed bool        `json:"sessionClosed,omitempty"`
}

var game *truco.Game
var locale = "pt-BR"
var nextEvent int64
var events []wasmEvent
var chatLimiter = chatguard.NewDefaultLimiter()

// variant is the rules variant chosen by the last startGame, like
// appcore.Runtime.variant: the running match decides what the bundle
// reports, and this is the fallback before/after one exists.
var variant = truco.VariantPaulista
var cpuProfile = truco.CPUProfileEquilibrado
var seriesWins [2]int
var seriesMatches int
var seriesRecorded bool
var lastPlayerName string
var lastNumPlayers = 2

// errInvalidVariant marks a startGame payload whose "variant" is not a rule
// set the engine knows. dispatch reports it with the same error code the
// server uses (browser-edition/cmd/httpapi startGame), instead of the
// generic game_action_failed.
var errInvalidVariant = errors.New("invalid_variant")
var errInvalidCPUProfile = errors.New("invalid_cpu_profile")

func main() {
	js.Global().Set("trucoWasmInit", js.FuncOf(initGame))
	js.Global().Set("trucoWasmDispatch", js.FuncOf(dispatch))
	js.Global().Set("trucoWasmSnapshot", js.FuncOf(snapshot))
	js.Global().Set("trucoWasmClose", js.FuncOf(closeGame))
	js.Global().Set("trucoWasmReady", true)
	select {}
}

func initGame(js.Value, []js.Value) any {
	game = nil
	locale = "pt-BR"
	variant = truco.VariantPaulista
	cpuProfile = truco.CPUProfileEquilibrado
	seriesWins = [2]int{}
	seriesMatches = 0
	seriesRecorded = false
	lastPlayerName = ""
	lastNumPlayers = 2
	events = nil
	nextEvent = 0
	chatLimiter = chatguard.NewDefaultLimiter()
	return encode(okResult())
}

func dispatch(_ js.Value, args []js.Value) any {
	if len(args) == 0 || args[0].Type() != js.TypeString {
		return encode(failResult("missing action", "invalid_intent"))
	}
	action := args[0].String()
	payload := map[string]any{}
	if len(args) > 1 && args[1].Type() == js.TypeString && args[1].String() != "" {
		if err := json.Unmarshal([]byte(args[1].String()), &payload); err != nil {
			return encode(failResult("invalid payload: "+err.Error(), "invalid_intent"))
		}
	}

	var err error
	switch action {
	case "snapshot", "pollEvents":
	case "setLocale":
		if v, ok := payload["locale"].(string); ok && (v == "pt-BR" || v == "en-US") {
			locale = v
		} else {
			err = errors.New("locale inválido")
		}
	case "startGame":
		err = startGame(payload)
	case "play":
		err = gameAction(payload, "play")
	case "truco", "accept", "refuse":
		err = gameAction(payload, action)
	case "newHand":
		if game == nil {
			err = errors.New("partida ausente")
		} else {
			game.StartNewHand()
			emit("match_updated", nil)
		}
	case "autoCpuLoopTick":
		err = tickCPU(12)
	case "sendChat":
		err = sendChat(payload)
	case "sendSignal":
		err = sendSignal(payload)
	case "requestRematch":
		err = requestRematch()
	case "closeSession", "reset":
		game = nil
		variant = truco.VariantPaulista
		cpuProfile = truco.CPUProfileEquilibrado
		seriesWins = [2]int{}
		seriesMatches = 0
		seriesRecorded = false
		emit("session_closed", nil)
		return encode(wasmResult{OK: true, SessionClosed: true})
	default:
		err = fmt.Errorf("unsupported local action: %s", action)
	}
	if err != nil {
		code := "game_action_failed"
		if errors.Is(err, errInvalidVariant) {
			code = "invalid_variant"
		} else if errors.Is(err, errInvalidCPUProfile) {
			code = "invalid_cpu_profile"
		} else if action == "sendChat" {
			code = "send_chat_failed"
		} else if action == "sendSignal" {
			code = "signal_failed"
		}
		return encode(failResult(err.Error(), code))
	}
	return encode(okResult())
}

func snapshot(js.Value, []js.Value) any { return encode(okResult()) }

func closeGame(js.Value, []js.Value) any {
	game = nil
	variant = truco.VariantPaulista
	events = nil
	return encode(wasmResult{OK: true, SessionClosed: true})
}

// startGame mirrors the server path for a solo match: the browser sends the
// same payload to both (browser-edition/cmd/httpapi startGame →
// appcore.NewOfflineGamePayload.Variant → truco.NewGameWithVariant). Since
// the browser's solo startGame always goes through this bridge, a variant
// ignored here would play paulista under a mineiro table.
func startGame(payload map[string]any) error {
	name, _ := payload["name"].(string)
	n := intValue(payload, "numPlayers", 2)
	if n != 4 {
		n = 2
	}
	v, err := parseVariant(payload)
	if err != nil {
		// Like the server: a bad variant fails before anything is torn
		// down, so a match already in progress survives the request.
		return err
	}
	prof, err := parseCPUProfile(payload)
	if err != nil {
		return err
	}
	names, cpus := offlinePlayers(name, n, locale)
	game, err = truco.NewGameWithVariant(names, cpus, v)
	if err != nil {
		return err
	}
	_ = game.SetCPUProfile(prof)
	variant = game.Variant().Normalize()
	cpuProfile = prof
	lastPlayerName = name
	lastNumPlayers = n
	if !boolValue(payload, "keepSeries") {
		seriesWins = [2]int{}
		seriesMatches = 0
	}
	seriesRecorded = false
	emit("session_ready", map[string]any{"mode": "offline_match"})
	emit("match_updated", nil)
	return nil
}

func parseCPUProfile(payload map[string]any) (truco.CPUProfile, error) {
	raw, present := payload["cpuProfile"]
	if !present || raw == nil {
		return truco.CPUProfileEquilibrado, nil
	}
	text, isString := raw.(string)
	if !isString {
		return "", fmt.Errorf("%w: cpuProfile must be string", errInvalidCPUProfile)
	}
	p, err := truco.ParseCPUProfile(text)
	if err != nil {
		return "", fmt.Errorf("%w: %v", errInvalidCPUProfile, err)
	}
	return p, nil
}

func sendSignal(payload map[string]any) error {
	if game == nil {
		return errors.New("partida ausente")
	}
	raw, _ := payload["signal"].(string)
	outcome, err := game.SendPartnerSignal(0, raw)
	if err != nil {
		return err
	}
	emit("partner_signal", map[string]any{
		"seat":   outcome.SenderSeat,
		"signal": outcome.Signal,
		"caught": outcome.Caught,
	})
	return nil
}

func requestRematch() error {
	if game == nil {
		return errors.New("partida ausente")
	}
	if !game.MatchEnded() {
		return errors.New("partida ainda em andamento")
	}
	names, cpus := offlinePlayers(lastPlayerName, lastNumPlayers, locale)
	next, err := truco.NewGameWithVariant(names, cpus, variant)
	if err != nil {
		return err
	}
	_ = next.SetCPUProfile(cpuProfile)
	game = next
	seriesRecorded = false
	emit("match_updated", nil)
	return nil
}

// parseVariant reads the optional "variant" field exactly like the server
// (httpapi.variantVal + truco.ParseVariant): absent or null means paulista,
// a non-string or unknown value is a client error (invalid_variant).
func parseVariant(payload map[string]any) (truco.Variant, error) {
	raw, present := payload["variant"]
	if !present || raw == nil {
		return truco.VariantPaulista, nil
	}
	text, isString := raw.(string)
	if !isString {
		return "", fmt.Errorf("%w: variant must be %q or %q", errInvalidVariant, truco.VariantPaulista, truco.VariantMineiro)
	}
	v, err := truco.ParseVariant(strings.TrimSpace(text))
	if err != nil {
		return "", fmt.Errorf("%w: %v", errInvalidVariant, err)
	}
	return v, nil
}

// currentVariant mirrors appcore.Runtime.currentVariantLocked for the solo
// session: a running match decides; otherwise the last startGame choice
// (paulista when nothing was started or after a close).
func currentVariant() truco.Variant {
	if game != nil {
		return game.Variant().Normalize()
	}
	return variant.Normalize()
}

// offlinePlayers mirrors browser-edition/cmd/httpapi.offlinePlayers so a solo
// match shows the same seat names with or without the server — in the session
// locale (setLocale, pt-BR by default), like the server's rt.Locale().
func offlinePlayers(name string, numPlayers int, locale string) ([]string, []bool) {
	names := make([]string, numPlayers)
	cpus := make([]bool, numPlayers)
	for i := 0; i < numPlayers; i++ {
		if i == 0 {
			names[i] = strings.TrimSpace(name)
			if names[i] == "" {
				names[i] = "Voce"
				if isEnglish(locale) {
					names[i] = "You"
				}
			}
			continue
		}
		names[i] = offlineCPUName(i, locale)
		cpus[i] = true
	}
	return names, cpus
}

// isEnglish mirrors the server's locale test (strings.HasPrefix(lower, "en")).
func isEnglish(locale string) bool {
	return strings.HasPrefix(strings.ToLower(locale), "en")
}

// offlineCPUName mirrors browser-edition/cmd/httpapi.offlineCPUName: the CPU
// seat is the chat author, so it follows the session locale.
func offlineCPUName(seat int, locale string) string {
	if isEnglish(locale) {
		switch seat {
		case 1:
			return "CPU-opp-1"
		case 2:
			return "CPU-partner"
		case 3:
			return "CPU-opp-2"
		default:
			return "CPU-" + strconv.Itoa(seat+1)
		}
	}
	switch seat {
	case 1:
		return "CPU-adv-1"
	case 2:
		return "CPU-amiga"
	case 3:
		return "CPU-adv-2"
	default:
		return "CPU-" + strconv.Itoa(seat+1)
	}
}

func gameAction(payload map[string]any, action string) error {
	if game == nil {
		return errors.New("partida ausente")
	}
	playerID := 0
	switch action {
	case "play":
		idx := intValue(payload, "cardIndex", -1)
		if boolValue(payload, "faceDown") {
			if err := game.PlayCardFaceDown(playerID, idx); err != nil {
				return err
			}
		} else if err := game.PlayCard(playerID, idx); err != nil {
			return err
		}
	case "truco":
		if pending := game.PendingTeamToRespond(); pending != -1 && game.TeamOfPlayer(playerID) == pending {
			if err := game.RaiseTruco(playerID); err != nil {
				return err
			}
		} else if err := game.AskTruco(playerID); err != nil {
			return err
		}
	case "accept", "refuse":
		pending11, _ := game.IsMaoDeOnzePending()
		if pending11 {
			if err := game.RespondMaoDeOnze(playerID, action == "accept"); err != nil {
				return err
			}
		} else if err := game.RespondTruco(playerID, action == "accept"); err != nil {
			return err
		}
	}
	emit("match_updated", nil)
	return nil
}

func tickCPU(maxSteps int) error {
	if game == nil {
		return nil
	}
	if maxSteps <= 0 {
		maxSteps = 12
	}
	for i := 0; i < maxSteps; i++ {
		isCPU, pid := game.IsCPUTurn()
		if !isCPU {
			break
		}
		action := truco.DecideCPUActionCpp(game, pid)
		var err error
		switch action.Kind {
		case "ask_truco":
			err = game.AskTruco(pid)
		case "raise":
			err = game.RaiseTruco(pid)
		case "accept", "refuse":
			pending11, _ := game.IsMaoDeOnzePending()
			if pending11 {
				err = game.RespondMaoDeOnze(pid, action.Kind == "accept")
			} else {
				err = game.RespondTruco(pid, action.Kind == "accept")
			}
		case "play":
			err = game.PlayCard(pid, action.CardIndex)
		case "play_facedown":
			err = game.PlayCardFaceDown(pid, action.CardIndex)
		}
		if err != nil {
			return err
		}
		emit("match_updated", nil)
	}
	return nil
}

func sendChat(payload map[string]any) error {
	if game == nil {
		return errors.New("partida ausente")
	}
	raw, _ := payload["message"].(string)
	clean, err := chatLimiter.CheckAndRecord("local", raw)
	if err != nil {
		return err
	}
	emit("chat", map[string]any{"author": "local", "text": clean})
	if author, reply, ok := truco.HandlePartnerChat(game, 0, clean, locale); ok {
		emit("chat", map[string]any{"author": author, "text": reply})
	}
	return nil
}

func okResult() wasmResult {
	return wasmResult{OK: true, Bundle: bundle(), Events: drainEvents()}
}

func failResult(message, code string) wasmResult {
	return wasmResult{OK: false, Error: message, Code: code, Bundle: bundle(), Events: drainEvents()}
}

func bundle() wasmBundle {
	var out wasmBundle
	out.Versions.CoreAPIVersion = 1
	out.Versions.ProtocolVersion = 1
	out.Versions.SnapshotSchema = 2
	out.Mode = "idle"
	out.Locale = locale
	out.Variant = string(currentVariant())
	out.Connection.Status = "idle"
	if game != nil {
		snap := game.Snapshot(0)
		if snap.MatchFinished && !seriesRecorded && (snap.WinnerTeam == 0 || snap.WinnerTeam == 1) {
			seriesRecorded = true
			seriesWins[snap.WinnerTeam]++
			seriesMatches++
		}
		out.Mode = "offline_match"
		out.Match = &snap
		out.Series = &seriesSnapshot{
			Team0Wins:     seriesWins[0],
			Team1Wins:     seriesWins[1],
			MatchesPlayed: seriesMatches,
			TargetWins:    2,
			RematchNeeded: 1,
		}
		out.Connection.Status = "offline_match"
		out.UI.Actions = actionsFor(snap)
	}
	out.Connection.LastEventSeq = nextEvent
	out.Diagnostics.EventBacklog = len(events)
	return out
}

func actionsFor(s truco.Snapshot) actionSnapshot {
	out := actionSnapshot{LocalPlayerID: 0, LocalTeam: teamOf(s, 0), CanCloseSession: true}
	handActive := !s.MatchFinished && !s.CurrentHand.Finished
	respond11 := handActive && s.CurrentHand.MaoDeOnzePending && s.CurrentHand.MaoDeOnzeTeam == out.LocalTeam
	respondTruco := handActive && s.PendingRaiseFor == out.LocalTeam
	out.MustRespond = respond11 || respondTruco
	out.CanAccept = out.MustRespond
	out.CanRefuse = out.MustRespond
	out.CanPlayCard = handActive && s.TurnPlayer == out.LocalPlayerID && s.PendingRaiseFor == -1 && !s.CurrentHand.MaoDeOnzePending
	out.CanPlayFaceDown = out.CanPlayCard && s.CurrentHand.Round >= 2 && !s.CurrentHand.IsMaoDeFerro
	out.CanAskOrRaise = handActive && ((s.TurnPlayer == out.LocalPlayerID && s.PendingRaiseFor == -1 && !s.CurrentHand.MaoDeOnzePending && s.CanAskTruco) || (respondTruco && s.PendingRaiseTo < truco.TargetPoints))
	out.CanNewHand = !s.MatchFinished
	out.CanSendSignal = handActive && s.NumPlayers == 4 && !s.CurrentHand.IsMaoDeFerro
	out.CanRequestRematch = s.MatchFinished
	return out
}

func teamOf(s truco.Snapshot, id int) int {
	for _, p := range s.Players {
		if p.ID == id {
			return p.Team
		}
	}
	return -1
}

func emit(kind string, payload any) {
	nextEvent++
	events = append(events, wasmEvent{Kind: kind, Sequence: nextEvent, Timestamp: time.Now().UTC().Format(time.RFC3339Nano), Payload: payload})
	if len(events) > 256 {
		events = events[len(events)-256:]
	}
}

func drainEvents() []wasmEvent {
	out := append([]wasmEvent(nil), events...)
	events = nil
	return out
}

func encode(v wasmResult) string {
	b, err := json.Marshal(v)
	if err != nil {
		return `{"ok":false,"error":"json encode failed","error_code":"encode_failed"}`
	}
	return string(b)
}

func intValue(m map[string]any, key string, fallback int) int {
	if v, ok := m[key].(float64); ok {
		return int(v)
	}
	return fallback
}

func boolValue(m map[string]any, key string) bool {
	v, _ := m[key].(bool)
	return v
}
