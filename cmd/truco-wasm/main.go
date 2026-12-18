//go:build js && wasm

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

	"truco-tui/internal/truco"
)

type wasmEvent struct {
	Kind      string `json:"kind"`
	Sequence  int64  `json:"sequence"`
	Timestamp string `json:"timestamp"`
	Payload   any    `json:"payload,omitempty"`
}

type actionSnapshot struct {
	LocalPlayerID   int  `json:"local_player_id"`
	LocalTeam       int  `json:"local_team"`
	CanPlayCard     bool `json:"can_play_card"`
	CanPlayFaceDown bool `json:"can_play_face_down"`
	CanAskOrRaise   bool `json:"can_ask_or_raise"`
	MustRespond     bool `json:"must_respond"`
	CanAccept       bool `json:"can_accept"`
	CanRefuse       bool `json:"can_refuse"`
	CanNewHand      bool `json:"can_new_hand"`
	CanCloseSession bool `json:"can_close_session"`
}

type wasmBundle struct {
	Versions struct {
		CoreAPIVersion  int `json:"core_api_version"`
		ProtocolVersion int `json:"protocol_version"`
		SnapshotSchema  int `json:"snapshot_schema_version"`
	} `json:"versions"`
	Mode   string          `json:"mode"`
	Locale string          `json:"locale"`
	Match  *truco.Snapshot `json:"match,omitempty"`
	UI     struct {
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
	events = nil
	nextEvent = 0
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
	case "closeSession", "reset":
		game = nil
		emit("session_closed", nil)
		return encode(wasmResult{OK: true, SessionClosed: true})
	default:
		err = fmt.Errorf("unsupported local action: %s", action)
	}
	if err != nil {
		return encode(failResult(err.Error(), "game_action_failed"))
	}
	return encode(okResult())
}

func snapshot(js.Value, []js.Value) any { return encode(okResult()) }

func closeGame(js.Value, []js.Value) any {
	game = nil
	events = nil
	return encode(wasmResult{OK: true, SessionClosed: true})
}

func startGame(payload map[string]any) error {
	name, _ := payload["name"].(string)
	n := intValue(payload, "numPlayers", 2)
	if n != 4 {
		n = 2
	}
	names, cpus := offlinePlayers(name, n)
	var err error
	game, err = truco.NewGame(names, cpus)
	if err == nil {
		emit("session_ready", map[string]any{"mode": "offline_match"})
		emit("match_updated", nil)
	}
	return err
}

// offlinePlayers mirrors browser-edition/cmd/httpapi.offlinePlayers so a solo
// match shows the same seat names with or without the server.
func offlinePlayers(name string, numPlayers int) ([]string, []bool) {
	names := make([]string, numPlayers)
	cpus := make([]bool, numPlayers)
	for i := 0; i < numPlayers; i++ {
		if i == 0 {
			names[i] = strings.TrimSpace(name)
			if names[i] == "" {
				names[i] = "Voce"
			}
			continue
		}
		names[i] = offlineCPUName(i)
		cpus[i] = true
	}
	return names, cpus
}

// offlineCPUName mirrors browser-edition/cmd/httpapi.offlineCPUName.
func offlineCPUName(seat int) string {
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
	text, _ := payload["message"].(string)
	if text == "" {
		return errors.New("mensagem vazia")
	}
	emit("chat", map[string]any{"author": "local", "text": text})
	if author, reply, ok := truco.HandlePartnerChat(game, 0, text, locale); ok {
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
	out.Connection.Status = "idle"
	if game != nil {
		snap := game.Snapshot(0)
		out.Mode = "offline_match"
		out.Match = &snap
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
