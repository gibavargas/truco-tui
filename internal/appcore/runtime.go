package appcore

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"truco-tui/internal/chatguard"
	"truco-tui/internal/netp2p"
	"truco-tui/internal/truco"
	"truco-tui/internal/ui"
)

type Runtime struct {
	mu sync.Mutex

	config     RuntimeConfig
	locale     string
	mode       string
	host       *netp2p.HostSession
	client     *netp2p.ClientSession
	game       *truco.Game
	variant    truco.Variant
	cpuProfile truco.CPUProfile
	localSeat  int
	inviteKey  string
	seedLo     uint64
	seedHi     uint64
	useSeed    bool
	closed     bool
	sessionGen uint64

	lastError *AppError
	nextSeq   int64
	events    []AppEvent
	eventLog  []string

	match               *truco.Snapshot
	lobby               *LobbySnapshot
	network             *NetworkSnapshot
	permanentCPUs       map[int]bool
	seriesTeamWins      [2]int
	seriesMatches       int
	seriesRecordedMatch bool
	rematchVotes        map[int]bool
	nextCPUActionAfter  time.Time
	chatGuard           *chatguard.Limiter
}

func NewRuntime() *Runtime {
	return NewRuntimeWithConfig(RuntimeConfig{})
}

func NewRuntimeWithConfig(config RuntimeConfig) *Runtime {
	return &Runtime{
		config:    config,
		locale:    LocalePTBR,
		mode:      ModeIdle,
		localSeat: -1,
		chatGuard: chatguard.NewDefaultLimiter(),
	}
}

func (r *Runtime) Versions() CoreVersions {
	return CoreVersions{
		CoreAPIVersion:  CoreAPIVersion,
		ProtocolVersion: netp2p.ProtocolVersion,
		SnapshotSchema:  SnapshotSchemaMajor,
	}
}

func (r *Runtime) DispatchIntent(intent AppIntent) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed {
		return errors.New("runtime encerrado")
	}
	r.recordIntentLocked(intent)

	switch intent.Kind {
	case IntentSetLocale:
		var payload SetLocalePayload
		if err := decodeIntentPayload(intent.Payload, &payload); err != nil {
			return r.failLocked("invalid_intent", err)
		}
		norm, ok := ui.NormalizeLocale(payload.Locale)
		if !ok {
			return r.failLocked("invalid_locale", fmt.Errorf("locale inválido: %s", payload.Locale))
		}
		r.clearErrorLocked()
		r.locale = norm
		r.queueEventLocked(EventLocaleChanged, map[string]any{"locale": r.locale})
		return nil

	case IntentNewOfflineGame:
		var payload NewOfflineGamePayload
		if err := decodeIntentPayload(intent.Payload, &payload); err != nil {
			return r.failLocked("invalid_intent", err)
		}
		return r.startOfflineLocked(payload)

	case IntentNewHand:
		return r.newHandLocked()

	case IntentCreateHostSession:
		var payload CreateHostPayload
		if err := decodeIntentPayload(intent.Payload, &payload); err != nil {
			return r.failLocked("invalid_intent", err)
		}
		return r.createHostLocked(payload)

	case IntentStartHostedMatch:
		var payload StartHostedMatchPayload
		if len(strings.TrimSpace(string(intent.Payload))) > 0 {
			if err := decodeIntentPayload(intent.Payload, &payload); err != nil {
				return r.failLocked("invalid_intent", err)
			}
		}
		return r.startHostedMatchWithOptionsLocked(payload)

	case IntentJoinSession:
		var payload JoinSessionPayload
		if err := decodeIntentPayload(intent.Payload, &payload); err != nil {
			return r.failLocked("invalid_intent", err)
		}
		return r.joinSessionLocked(payload)

	case IntentGameAction:
		var payload GameActionPayload
		if err := decodeIntentPayload(intent.Payload, &payload); err != nil {
			return r.failLocked("invalid_intent", err)
		}
		return r.applyGameActionLocked(payload)

	case IntentTick:
		var payload TickPayload
		if err := decodeIntentPayload(intent.Payload, &payload); err != nil {
			return r.failLocked("invalid_intent", err)
		}
		return r.tickLocked(payload.MaxSteps)

	case IntentSendChat:
		var payload SendChatPayload
		if err := decodeIntentPayload(intent.Payload, &payload); err != nil {
			return r.failLocked("invalid_intent", err)
		}
		return r.sendChatLocked(payload.Text)

	case IntentVoteHost:
		if len(strings.TrimSpace(string(intent.Payload))) == 0 {
			return r.failLocked("invalid_intent", errors.New("payload de vote_host obrigatório"))
		}
		var raw struct {
			CandidateSeat *int `json:"candidate_seat"`
		}
		if err := json.Unmarshal(intent.Payload, &raw); err != nil || raw.CandidateSeat == nil {
			return r.failLocked("invalid_intent", errors.New("candidate_seat obrigatório"))
		}
		return r.voteHostLocked(*raw.CandidateSeat)

	case IntentRequestReplacementInvite:
		if len(strings.TrimSpace(string(intent.Payload))) == 0 {
			return r.failLocked("invalid_intent", errors.New("payload de request_replacement_invite obrigatório"))
		}
		var raw struct {
			TargetSeat *int `json:"target_seat"`
		}
		if err := json.Unmarshal(intent.Payload, &raw); err != nil || raw.TargetSeat == nil {
			return r.failLocked("invalid_intent", errors.New("target_seat obrigatório"))
		}
		return r.requestReplacementInviteLocked(*raw.TargetSeat)

	case IntentRequestRematch:
		return r.requestRematchLocked()

	case IntentSendSignal:
		var payload SendSignalPayload
		if err := decodeIntentPayload(intent.Payload, &payload); err != nil {
			return r.failLocked("invalid_intent", err)
		}
		return r.sendSignalLocked(payload.Signal)

	case IntentCloseSession:
		r.clearErrorLocked()
		oldHost, oldClient := r.detachSessionLocked()
		r.queueEventLocked(EventSessionClosed, nil)
		r.mu.Unlock()
		closeSessions(oldHost, oldClient)
		r.mu.Lock()
		return nil
	}

	return r.failLocked("unknown_intent", fmt.Errorf("intent desconhecido: %s", intent.Kind))
}

func (r *Runtime) PollEvent() (AppEvent, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.events) == 0 {
		return AppEvent{}, false
	}
	ev := r.events[0]
	r.events = r.events[1:]
	return ev, true
}

func (r *Runtime) SnapshotBundle() SnapshotBundle {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snapshotBundleLocked()
}

func (r *Runtime) SnapshotJSON() (string, error) {
	b, err := json.Marshal(r.SnapshotBundle())
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (r *Runtime) Close() error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	oldHost, oldClient := r.detachSessionLocked()
	r.mu.Unlock()
	closeSessions(oldHost, oldClient)
	return nil
}

// currentVariantLocked resolve a variante exposta no bundle: a da partida
// em andamento manda; sem partida, a da sessão/lobby; padrão paulista.
func (r *Runtime) currentVariantLocked(match *truco.Snapshot, lobby *LobbySnapshot) truco.Variant {
	if match != nil {
		return match.Variant.Normalize()
	}
	if lobby != nil && lobby.Variant != "" {
		return truco.Variant(lobby.Variant).Normalize()
	}
	return r.variant.Normalize()
}

// Locale returns the session locale ("pt-BR" or "en-US") so hosts can
// localize generated names (e.g. CPU seats) the same way chat is localized.
func (r *Runtime) Locale() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.activeLocale()
}

func (r *Runtime) activeLocale() string {
	if r.locale == "" {
		return LocalePTBR
	}
	return r.locale
}

func (r *Runtime) snapshotBundleLocked() SnapshotBundle {
	var match *truco.Snapshot
	if r.match != nil {
		s := cloneMatchSnapshot(*r.match)
		match = &s
	}
	var lobby *LobbySnapshot
	if r.lobby != nil {
		c := cloneLobbySnapshot(*r.lobby)
		lobby = &c
	}
	return SnapshotBundle{
		Versions: r.Versions(),
		Mode:     r.mode,
		Locale:   r.activeLocale(),
		Variant:  string(r.currentVariantLocked(match, lobby)),
		Match:    match,
		Lobby:    lobby,
		Series:   r.seriesSnapshotLocked(),
		UI:       r.uiStateLocked(match, lobby),
		Connection: ConnectionSnapshot{
			Status:       r.mode,
			IsOnline:     strings.Contains(r.mode, "host") || strings.Contains(r.mode, "client"),
			IsHost:       strings.Contains(r.mode, "host"),
			Network:      r.currentNetworkSnapshotLocked(),
			LastError:    cloneError(r.lastError),
			LastEventSeq: r.nextSeq,
		},
		Diagnostics: DiagnosticsSnapshot{
			EventBacklog: len(r.events),
			ReplaySeedLo: r.seedLo,
			ReplaySeedHi: r.seedHi,
			EventLog:     append([]string(nil), r.eventLog...),
		},
	}
}

func (r *Runtime) recordIntentLocked(intent AppIntent) {
	raw := intent.Kind
	if len(intent.Payload) > 0 {
		raw += ":" + string(redactIntentPayload(intent.Payload))
	}
	r.eventLog = append(r.eventLog, raw)
	if len(r.eventLog) > 256 {
		r.eventLog = r.eventLog[len(r.eventLog)-256:]
	}
}

// redactIntentPayload mascara segredos (ex.: a chave de convite do
// join_session) antes de o payload entrar no event_log, que vai no
// bundle.diagnostics entregue ao browser. Payload não-JSON é omitido
// por segurança se contiver um campo "key" aparente.
func redactIntentPayload(payload json.RawMessage) json.RawMessage {
	var decoded any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		if strings.Contains(string(payload), `"key"`) {
			return json.RawMessage(`{"redacted":true}`)
		}
		return payload
	}
	if !redactValue(decoded) {
		return payload
	}
	out, err := json.Marshal(decoded)
	if err != nil {
		return json.RawMessage(`{"redacted":true}`)
	}
	return out
}

func redactValue(v any) bool {
	switch node := v.(type) {
	case map[string]any:
		changed := false
		for k, child := range node {
			if k == "key" || k == "invite_key" || k == "inviteKey" {
				node[k] = "***"
				changed = true
				continue
			}
			if redactValue(child) {
				changed = true
			}
		}
		return changed
	case []any:
		changed := false
		for _, child := range node {
			if redactValue(child) {
				changed = true
			}
		}
		return changed
	default:
		return false
	}
}

func (r *Runtime) queueEventLocked(kind string, payload any) {
	r.nextSeq++
	r.events = append(r.events, AppEvent{
		Kind:      kind,
		Sequence:  r.nextSeq,
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		Payload:   payload,
	})
	if len(r.events) > 256 {
		r.events = r.events[len(r.events)-256:]
	}
}

func (r *Runtime) failLocked(code string, err error) error {
	r.lastError = &AppError{Code: code, Message: err.Error()}
	r.queueEventLocked(EventError, r.lastError)
	return err
}

func (r *Runtime) clearErrorLocked() {
	r.lastError = nil
}

func (r *Runtime) tailnetStateDir() string {
	if strings.TrimSpace(r.config.AppDataDir) == "" {
		return ""
	}
	return filepath.Join(strings.TrimSpace(r.config.AppDataDir), "tailnet")
}

func closeSessions(h *netp2p.HostSession, c *netp2p.ClientSession) {
	if h != nil {
		_ = h.Close()
	}
	if c != nil {
		_ = c.Close()
	}
}

func (r *Runtime) detachSessionLocked() (*netp2p.HostSession, *netp2p.ClientSession) {
	r.sessionGen++
	h := r.host
	c := r.client
	r.host = nil
	r.client = nil
	r.game = nil
	r.variant = truco.VariantPaulista
	r.cpuProfile = truco.CPUProfileEquilibrado
	r.match = nil
	r.lobby = nil
	r.network = nil
	r.permanentCPUs = nil
	r.seriesTeamWins = [2]int{}
	r.seriesMatches = 0
	r.seriesRecordedMatch = false
	r.rematchVotes = nil
	r.mode = ModeIdle
	r.localSeat = -1
	r.inviteKey = ""
	r.seedLo = 0
	r.seedHi = 0
	r.useSeed = false
	r.nextCPUActionAfter = time.Time{}
	return h, c
}

func (r *Runtime) teardownSessionLocked() {
	h, c := r.detachSessionLocked()
	closeSessions(h, c)
}

func (r *Runtime) startOfflineLocked(payload NewOfflineGamePayload) error {
	variant, err := truco.ParseVariant(payload.Variant)
	if err != nil {
		return r.failLocked("invalid_variant", err)
	}
	profile, err := truco.ParseCPUProfile(payload.CPUProfile)
	if err != nil {
		return r.failLocked("invalid_cpu_profile", err)
	}
	r.teardownSessionLocked()
	r.clearErrorLocked()

	var game *truco.Game
	if payload.SeedLo != 0 || payload.SeedHi != 0 {
		r.seedLo, r.seedHi, r.useSeed = payload.SeedLo, payload.SeedHi, true
		game, err = truco.NewGameWithSeedAndVariant(payload.PlayerNames, payload.CPUFlags, variant, payload.SeedLo, payload.SeedHi)
	} else {
		r.seedLo, r.seedHi, r.useSeed = 0, 0, false
		game, err = truco.NewGameWithVariant(payload.PlayerNames, payload.CPUFlags, variant)
	}
	if err != nil {
		return r.failLocked("create_offline_failed", err)
	}
	_ = game.SetCPUProfile(profile)
	r.variant = variant
	r.cpuProfile = profile
	r.game = game
	r.mode = ModeOfflineMatch
	r.localSeat = 0
	snap := game.Snapshot(0)
	r.setMatchLocked(snap)
	r.lobby = nil
	r.network = nil
	gen := r.sessionGen
	go r.runGameTicker(gen)
	r.queueEventLocked(EventSessionReady, map[string]any{"mode": r.mode})
	return nil
}

func (r *Runtime) newHandLocked() error {
	switch r.mode {
	case ModeOfflineMatch, ModeHostMatch:
		if r.game == nil {
			return r.failLocked("invalid_state", errors.New("partida ausente"))
		}
		if r.game.MatchEnded() {
			return r.failLocked("invalid_state", errors.New("partida já encerrada"))
		}
		r.clearErrorLocked()
		r.game.StartNewHand()
		r.setMatchLocked(r.game.Snapshot(r.localSeat))
		if r.mode == ModeHostMatch && r.host != nil {
			pushSnapshotsToClients(r.host, r.game)
			r.updateHostLobbyLocked()
		}
		return nil
	default:
		return r.failLocked("invalid_state", fmt.Errorf("nova mão indisponível no modo %s", r.mode))
	}
}

func (r *Runtime) createHostLocked(payload CreateHostPayload) error {
	variant, err := truco.ParseVariant(payload.Variant)
	if err != nil {
		return r.failLocked("invalid_variant", err)
	}
	r.teardownSessionLocked()
	r.clearErrorLocked()
	r.variant = variant
	if payload.BindAddr == "" {
		payload.BindAddr = "0.0.0.0:0"
	}
	coordinatorURL := firstNonEmpty(payload.CoordinatorURL, r.config.CoordinatorURL)
	tailnetControlURL := firstNonEmpty(payload.TailnetControlURL, r.config.TailnetControlURL)
	host, key, err := netp2p.NewHostSessionWithConfig(payload.BindAddr, payload.HostName, payload.NumPlayers, netp2p.HostConfig{
		Variant:               string(variant),
		RelayURL:              payload.RelayURL,
		TransportMode:         payload.TransportMode,
		TailnetCoordinatorURL: coordinatorURL,
		TailnetControlURL:     tailnetControlURL,
		TailnetStateDir:       r.tailnetStateDir(),
	})
	if err != nil {
		return r.failLocked("create_host_failed", err)
	}
	r.host = host
	r.mode = ModeHostLobby
	r.localSeat = 0
	r.inviteKey = key
	r.updateHostLobbyLocked()
	r.queueEventLocked(EventHostCreated, map[string]any{"invite_key": key})
	gen := r.sessionGen
	go r.runHostEventLoop(gen, host)
	return nil
}

func (r *Runtime) startHostedMatchLocked() error {
	return r.startHostedMatchWithOptionsLocked(StartHostedMatchPayload{})
}

func (r *Runtime) startHostedMatchWithOptionsLocked(payload StartHostedMatchPayload) error {
	if r.host == nil {
		return r.failLocked("invalid_state", errors.New("host ausente"))
	}
	profile, err := truco.ParseCPUProfile(payload.CPUProfile)
	if err != nil {
		return r.failLocked("invalid_cpu_profile", err)
	}
	var cpuFlags []bool
	if payload.FillWithCPU {
		slots := r.host.Slots()
		cpuNames := make([]string, len(slots))
		isEN := strings.HasPrefix(strings.ToLower(r.activeLocale()), "en")
		for i := range cpuNames {
			if isEN {
				switch i {
				case 1:
					cpuNames[i] = "CPU-opp-1"
				case 2:
					cpuNames[i] = "CPU-partner"
				case 3:
					cpuNames[i] = "CPU-opp-2"
				default:
					cpuNames[i] = fmt.Sprintf("CPU-%d", i+1)
				}
			} else {
				switch i {
				case 1:
					cpuNames[i] = "CPU-adv-1"
				case 2:
					cpuNames[i] = "CPU-amiga"
				case 3:
					cpuNames[i] = "CPU-adv-2"
				default:
					cpuNames[i] = fmt.Sprintf("CPU-%d", i+1)
				}
			}
		}
		cpuFlags, err = r.host.StartGameWithCPUFill(cpuNames)
		if err != nil {
			return r.failLocked("start_hosted_match_failed", err)
		}
	} else {
		if err := r.host.StartGame(); err != nil {
			return r.failLocked("start_hosted_match_failed", err)
		}
		cpuFlags = make([]bool, len(r.host.Slots()))
	}
	game, err := truco.NewGameWithVariant(r.host.Slots(), cpuFlags, r.variant)
	if err != nil {
		return r.failLocked("create_host_game_failed", err)
	}
	_ = game.SetCPUProfile(profile)
	r.cpuProfile = profile
	r.permanentCPUs = map[int]bool{}
	for i, isCPU := range cpuFlags {
		if isCPU {
			r.permanentCPUs[i] = true
		}
	}
	r.rematchVotes = map[int]bool{}
	r.seriesRecordedMatch = false
	r.clearErrorLocked()
	r.game = game
	r.mode = ModeHostMatch
	snap := game.Snapshot(0)
	r.setMatchLocked(snap)
	pushSnapshotsToClients(r.host, game)
	r.updateHostLobbyLocked()
	gen := r.sessionGen
	go r.runHostActionLoop(gen, r.host)
	go r.runGameTicker(gen)
	r.queueEventLocked(EventMatchStarted, map[string]any{"mode": r.mode})
	return nil
}

func (r *Runtime) joinSessionLocked(payload JoinSessionPayload) error {
	r.teardownSessionLocked()
	r.clearErrorLocked()
	client, err := netp2p.JoinSession(payload.Key, payload.PlayerName, payload.DesiredRole)
	if err != nil {
		return r.failLocked("join_session_failed", err)
	}
	r.client = client
	r.mode = ModeClientLobby
	r.localSeat = client.AssignedSeat()
	r.lobby = &LobbySnapshot{
		Role: client.DesiredRole(),
	}
	r.updateClientLobbyLocked()
	gen := r.sessionGen
	go r.runClientLoop(gen, client)
	r.queueEventLocked(EventClientJoined, map[string]any{"seat": r.localSeat})
	return nil
}

func (r *Runtime) applyGameActionLocked(payload GameActionPayload) error {
	r.clearErrorLocked()
	switch r.mode {
	case ModeOfflineMatch:
		if err := applyGameActionHost(r.game, r.localSeat, payload); err != nil {
			return r.failLocked("game_action_failed", err)
		}
		r.setMatchLocked(r.game.Snapshot(r.localSeat))
		return nil
	case ModeHostMatch:
		if err := applyGameActionHost(r.game, r.localSeat, payload); err != nil {
			return r.failLocked("game_action_failed", err)
		}
		pushSnapshotsToClients(r.host, r.game)
		r.setMatchLocked(r.game.Snapshot(r.localSeat))
		return nil
	case ModeClientMatch:
		if r.client == nil {
			return r.failLocked("invalid_state", errors.New("cliente ausente"))
		}
		if err := r.client.SendGameActionWithOptions(payload.Action, payload.CardIndex, payload.FaceDown); err != nil {
			return r.failLocked("game_action_failed", err)
		}
		return nil
	default:
		return r.failLocked("invalid_state", fmt.Errorf("ação de jogo indisponível no modo %s", r.mode))
	}
}

func (r *Runtime) tickLocked(maxSteps int) error {
	_, err := runTickLoop(maxSteps, func() {
		if r.mode == ModeHostMatch {
			r.syncProvisionalCPUsLocked()
		}
	}, r.stepCPUIfNeededLocked, func() {
		if r.mode == ModeHostMatch && r.host != nil {
			pushSnapshotsToClients(r.host, r.game)
		}
	})
	if err != nil {
		return r.failLocked("cpu_step_failed", err)
	}
	r.clearErrorLocked()
	return nil
}

func runTickLoop(maxSteps int, beforeStep func(), step func() (bool, error), flush func()) (bool, error) {
	if maxSteps <= 0 {
		maxSteps = 6
	}
	changed := false
	for i := 0; i < maxSteps; i++ {
		if beforeStep != nil {
			beforeStep()
		}
		stepChanged, err := step()
		if err != nil {
			if changed && flush != nil {
				flush()
			}
			return changed, err
		}
		if !stepChanged {
			break
		}
		changed = true
	}
	if changed && flush != nil {
		flush()
	}
	return changed, nil
}

func (r *Runtime) sendChatLocked(text string) error {
	r.clearErrorLocked()
	switch r.mode {
	case ModeOfflineMatch:
		clean, err := r.chatGuard.CheckAndRecord("local", text)
		if err != nil {
			return r.failLocked("send_chat_failed", err)
		}
		r.queueEventLocked(EventChat, map[string]any{"author": "local", "text": clean})
		if author, reply, ok := truco.HandlePartnerChat(r.game, r.localSeat, clean, r.activeLocale()); ok {
			r.queueEventLocked(EventChat, map[string]any{"author": author, "text": reply})
		}
		return nil
	case ModeHostLobby, ModeHostMatch:
		if err := r.host.SendHostChat(text); err != nil {
			return r.failLocked("send_chat_failed", err)
		}
		if r.mode == ModeHostMatch && r.game != nil {
			if author, reply, ok := truco.HandlePartnerChat(r.game, r.localSeat, text, r.activeLocale()); ok {
				r.queueEventLocked(EventChat, map[string]any{"author": author, "text": reply})
			}
		}
		return nil
	case ModeClientLobby, ModeClientMatch:
		if err := r.client.SendChat(text); err != nil {
			return r.failLocked("send_chat_failed", err)
		}
		return nil
	default:
		return r.failLocked("invalid_state", fmt.Errorf("chat indisponível no modo %s", r.mode))
	}
}

func (r *Runtime) voteHostLocked(candidateSeat int) error {
	switch r.mode {
	case ModeHostLobby, ModeHostMatch:
		if err := r.host.CastHostVote(0, candidateSeat); err != nil {
			return r.failLocked("vote_host_failed", err)
		}
		r.clearErrorLocked()
		r.updateHostLobbyLocked()
		return nil
	case ModeClientLobby, ModeClientMatch:
		if err := r.client.SendHostVote(candidateSeat); err != nil {
			return r.failLocked("vote_host_failed", err)
		}
		r.clearErrorLocked()
		return nil
	default:
		return r.failLocked("invalid_state", fmt.Errorf("voto de host indisponível no modo %s", r.mode))
	}
}

func (r *Runtime) requestReplacementInviteLocked(targetSeat int) error {
	switch r.mode {
	case ModeHostLobby, ModeHostMatch:
		key, err := r.host.RequestReplacementInvite(0, targetSeat)
		if err != nil {
			return r.failLocked("replacement_invite_failed", err)
		}
		r.clearErrorLocked()
		r.queueEventLocked(EventReplacementInvite, map[string]any{"target_seat": targetSeat, "invite_key": key})
		return nil
	case ModeClientLobby, ModeClientMatch:
		if err := r.client.RequestReplacementInvite(targetSeat); err != nil {
			return r.failLocked("replacement_invite_failed", err)
		}
		r.clearErrorLocked()
		return nil
	default:
		return r.failLocked("invalid_state", fmt.Errorf("convite de substituição indisponível no modo %s", r.mode))
	}
}

func (r *Runtime) setMatchLocked(s truco.Snapshot) {
	prev := r.match
	r.match = &s
	if s.MatchFinished && !r.seriesRecordedMatch && (s.WinnerTeam == 0 || s.WinnerTeam == 1) {
		r.seriesRecordedMatch = true
		r.seriesTeamWins[s.WinnerTeam]++
		r.seriesMatches++
		r.rematchVotes = map[int]bool{}
	} else if !s.MatchFinished && prev != nil && prev.MatchFinished {
		r.seriesRecordedMatch = false
		r.rematchVotes = map[int]bool{}
	}
	if r.mode == ModeClientMatch {
		r.permanentCPUs = map[int]bool{}
		for _, p := range s.Players {
			if p.CPU && !p.ProvisionalCPU {
				r.permanentCPUs[p.ID] = true
			}
		}
	}
	r.scheduleNextCPUPaceLocked(prev, &s)
	r.queueEventLocked(EventMatchUpdated, s)
	r.maybeEmitPartnerQuestionLocked()
}

func (r *Runtime) maybeEmitPartnerQuestionLocked() {
	if r.game == nil || (r.mode != ModeOfflineMatch && r.mode != ModeHostMatch) {
		return
	}
	if author, question, ok := truco.GenerateCPUQuestion(r.game, r.localSeat, r.activeLocale()); ok {
		r.queueEventLocked(EventChat, map[string]any{"author": author, "text": question})
	}
}

func (r *Runtime) scheduleNextCPUPaceLocked(prev, next *truco.Snapshot) {
	now := time.Now()
	if next == nil {
		r.nextCPUActionAfter = time.Time{}
		return
	}
	if prev == nil {
		r.nextCPUActionAfter = now.Add(1000 * time.Millisecond)
		return
	}
	prevPoints := prev.MatchPoints[0] + prev.MatchPoints[1]
	nextPoints := next.MatchPoints[0] + next.MatchPoints[1]
	switch {
	case nextPoints > prevPoints:
		r.nextCPUActionAfter = now.Add(2200 * time.Millisecond)
	case next.LastTrickSeq > prev.LastTrickSeq:
		r.nextCPUActionAfter = now.Add(1650 * time.Millisecond)
	case next.PendingRaiseFor >= 0 && (next.PendingRaiseFor != prev.PendingRaiseFor || next.PendingRaiseTo != prev.PendingRaiseTo):
		r.nextCPUActionAfter = now.Add(1150 * time.Millisecond)
	case next.CurrentHand.MaoDeOnzePending && !prev.CurrentHand.MaoDeOnzePending:
		r.nextCPUActionAfter = now.Add(1150 * time.Millisecond)
	default:
		r.nextCPUActionAfter = now.Add(900 * time.Millisecond)
	}
}

func (r *Runtime) updateHostLobbyLocked() {
	if r.host == nil {
		r.lobby = nil
		r.network = nil
		return
	}
	slots := r.host.Slots()
	if r.mode == ModeHostMatch && r.game != nil {
		nameChanged := false
		for seat, name := range slots {
			if strings.TrimSpace(name) != "" && r.game.SetPlayerName(seat, name) {
				nameChanged = true
			}
		}
		if nameChanged {
			r.setMatchLocked(r.game.Snapshot(r.localSeat))
			pushSnapshotsToClients(r.host, r.game)
		}
	}
	r.lobby = &LobbySnapshot{
		Variant:        string(r.variant.Normalize()),
		InviteKey:      r.inviteKey,
		Slots:          slots,
		AssignedSeat:   0,
		NumPlayers:     len(slots),
		Started:        r.host.GameStarted(),
		HostSeat:       r.host.CurrentHostSeat(),
		ConnectedSeats: r.host.ConnectedSeats(),
	}
	r.network = r.buildHostNetworkSnapshotLocked()
	r.queueEventLocked(EventLobbyUpdated, r.lobby)
}

func (r *Runtime) updateClientLobbyLocked() {
	if r.client == nil {
		r.lobby = nil
		r.network = nil
		return
	}
	role := ""
	variant := string(r.variant.Normalize())
	if r.client != nil {
		// Variante anunciada pelo host já no lobby (join_ok/lobby_update).
		variant = string(r.client.Variant())
	}
	if r.lobby != nil {
		role = r.lobby.Role
		if r.client == nil && r.lobby.Variant != "" {
			variant = r.lobby.Variant
		}
	}
	if r.match != nil {
		variant = string(r.match.Variant.Normalize())
	}
	r.lobby = &LobbySnapshot{
		Variant:        variant,
		Slots:          r.client.Slots(),
		AssignedSeat:   r.client.AssignedSeat(),
		NumPlayers:     len(r.client.Slots()),
		Started:        r.client.GameStarted(),
		HostSeat:       r.client.CurrentHostSeat(),
		ConnectedSeats: r.client.ConnectedSeats(),
		Role:           role,
	}
	r.network = r.buildClientNetworkSnapshotLocked()
	r.queueEventLocked(EventLobbyUpdated, r.lobby)
}

func (r *Runtime) currentNetworkSnapshotLocked() *NetworkSnapshot {
	if r.network != nil {
		return cloneNetworkSnapshot(r.network)
	}
	switch {
	case r.host != nil:
		return cloneNetworkSnapshot(r.buildHostNetworkSnapshotLocked())
	case r.client != nil:
		return cloneNetworkSnapshot(r.buildClientNetworkSnapshotLocked())
	default:
		return nil
	}
}

func (r *Runtime) buildHostNetworkSnapshotLocked() *NetworkSnapshot {
	if r.host == nil {
		return nil
	}
	seatVersions := r.host.SeatProtocolVersions()
	diag := r.host.TransportDiagnostics()
	return &NetworkSnapshot{
		Transport:                 diag.SelectedTransport,
		RequestedTransport:        diag.RequestedTransport,
		DirectPathKnown:           diag.DirectPathKnown,
		DirectPath:                diag.DirectPath,
		RelayFallback:             diag.RelayFallback,
		CoordinatorStatus:         diag.CoordinatorStatus,
		CoordinatorURL:            diag.CoordinatorURL,
		TailnetNode:               diag.TailnetNode,
		TailnetAuthority:          diag.TailnetAuthority,
		TailnetServicePort:        diag.TailnetServicePort,
		FallbackReason:            diag.FallbackReason,
		SupportedProtocolVersions: netp2p.SupportedProtocolVersions(),
		SeatProtocolVersions:      seatVersions,
		MixedProtocolSession:      hasMixedProtocolVersions(seatVersions),
	}
}

func (r *Runtime) buildClientNetworkSnapshotLocked() *NetworkSnapshot {
	if r.client == nil {
		return nil
	}
	diag := r.client.TransportDiagnostics()
	return &NetworkSnapshot{
		Transport:                 diag.SelectedTransport,
		RequestedTransport:        diag.RequestedTransport,
		DirectPathKnown:           diag.DirectPathKnown,
		DirectPath:                diag.DirectPath,
		RelayFallback:             diag.RelayFallback,
		CoordinatorStatus:         diag.CoordinatorStatus,
		CoordinatorURL:            diag.CoordinatorURL,
		TailnetNode:               diag.TailnetNode,
		TailnetAuthority:          diag.TailnetAuthority,
		TailnetServicePort:        diag.TailnetServicePort,
		FallbackReason:            diag.FallbackReason,
		SupportedProtocolVersions: netp2p.SupportedProtocolVersions(),
		NegotiatedProtocolVersion: r.client.WireProtocolVersion(),
	}
}

func hasMixedProtocolVersions(seatVersions map[int]int) bool {
	seen := map[int]struct{}{}
	for _, version := range seatVersions {
		if version == 0 {
			continue
		}
		seen[version] = struct{}{}
		if len(seen) > 1 {
			return true
		}
	}
	return false
}

func cloneNetworkSnapshot(src *NetworkSnapshot) *NetworkSnapshot {
	if src == nil {
		return nil
	}
	out := &NetworkSnapshot{
		Transport:                 src.Transport,
		RequestedTransport:        src.RequestedTransport,
		DirectPathKnown:           src.DirectPathKnown,
		DirectPath:                src.DirectPath,
		RelayFallback:             src.RelayFallback,
		CoordinatorStatus:         src.CoordinatorStatus,
		CoordinatorURL:            src.CoordinatorURL,
		TailnetNode:               src.TailnetNode,
		TailnetAuthority:          src.TailnetAuthority,
		TailnetServicePort:        src.TailnetServicePort,
		FallbackReason:            src.FallbackReason,
		NegotiatedProtocolVersion: src.NegotiatedProtocolVersion,
		MixedProtocolSession:      src.MixedProtocolSession,
	}
	if len(src.SupportedProtocolVersions) > 0 {
		out.SupportedProtocolVersions = append([]int(nil), src.SupportedProtocolVersions...)
	}
	if len(src.SeatProtocolVersions) > 0 {
		out.SeatProtocolVersions = make(map[int]int, len(src.SeatProtocolVersions))
		for seat, version := range src.SeatProtocolVersions {
			out.SeatProtocolVersions[seat] = version
		}
	}
	return out
}

func (r *Runtime) queueRawNetEventLocked(ev string, isHost bool) bool {
	if strings.HasPrefix(ev, "[chat] ") {
		body := strings.TrimPrefix(ev, "[chat] ")
		author, text, found := strings.Cut(body, ": ")
		if found {
			r.queueEventLocked(EventChat, map[string]any{"author": author, "text": text})
		} else {
			r.queueEventLocked(EventChat, map[string]any{"author": "", "text": body})
		}
		// No host autoritativo, a fala de cada assento entra na leitura da IA
		// (parceiro lê como sinal; adversário lê com desconfiança).
		if isHost && r.game != nil && found && r.host != nil {
			if seat := r.host.SeatOfChatAuthor(author); seat >= 0 {
				r.game.ObserveTableTalk(seat, text)
			}
		}
		return false
	}
	if strings.HasPrefix(ev, "[replacement_invite] ") {
		rest := strings.TrimSpace(strings.TrimPrefix(ev, "[replacement_invite] "))
		seatStr, inviteKey, ok := strings.Cut(rest, " ")
		if ok {
			seatIdx, err := strconv.Atoi(strings.TrimSpace(seatStr))
			if err == nil {
				r.queueEventLocked(EventReplacementInvite, map[string]any{"target_seat": seatIdx, "invite_key": strings.TrimSpace(inviteKey)})
				return false
			}
		}
	}
	if strings.HasPrefix(ev, "[partner_signal] ") {
		parts := strings.Fields(strings.TrimPrefix(ev, "[partner_signal] "))
		if len(parts) >= 3 {
			seatIdx, err := strconv.Atoi(parts[0])
			if err == nil {
				r.queueEventLocked(EventPartnerSignal, map[string]any{
					"seat":   seatIdx,
					"signal": parts[1],
					"caught": parts[2] == "1",
				})
				return false
			}
		}
	}
	if strings.HasPrefix(ev, "[rematch_update] ") {
		raw := strings.TrimPrefix(ev, "[rematch_update] ")
		var data struct {
			Votes         []int       `json:"votes"`
			SeriesScore   map[int]int `json:"series_score"`
			SeriesMatches int         `json:"series_matches"`
		}
		if err := json.Unmarshal([]byte(raw), &data); err == nil {
			r.rematchVotes = map[int]bool{}
			for _, v := range data.Votes {
				r.rematchVotes[v] = true
			}
			if data.SeriesScore != nil {
				r.seriesTeamWins[0] = data.SeriesScore[0]
				r.seriesTeamWins[1] = data.SeriesScore[1]
			}
			if data.SeriesMatches > 0 {
				r.seriesMatches = data.SeriesMatches
			}
			r.queueEventLocked(EventRematchUpdated, map[string]any{
				"votes":          data.Votes,
				"series_matches": data.SeriesMatches,
			})
			return false
		}
	}
	if strings.HasPrefix(ev, "[erro] ") {
		msg := strings.TrimPrefix(ev, "[erro] ")
		r.queueEventLocked(EventError, &AppError{Code: "remote_error", Message: msg})
		return false
	}
	if strings.HasPrefix(ev, "[anticheat] ") {
		msg := strings.TrimPrefix(ev, "[anticheat] ")
		r.queueEventLocked(EventError, &AppError{Code: "anticheat_alert", Message: msg})
		return false
	}
	if isHost {
		r.updateHostLobbyLocked()
	} else {
		r.updateClientLobbyLocked()
	}
	r.queueEventLocked(EventSystem, map[string]any{"text": strings.TrimPrefix(ev, "[system] ")})
	return true
}

func (r *Runtime) runHostEventLoop(gen uint64, host *netp2p.HostSession) {
	for {
		select {
		case <-host.Done():
			return
		case ev, ok := <-host.Events():
			if !ok {
				return
			}
			r.mu.Lock()
			if r.closed || gen != r.sessionGen || r.host != host {
				r.mu.Unlock()
				return
			}
			r.queueRawNetEventLocked(ev, true)
			r.mu.Unlock()
		}
	}
}

func (r *Runtime) runHostActionLoop(gen uint64, host *netp2p.HostSession) {
	for {
		select {
		case <-host.Done():
			return
		case action, ok := <-host.Actions():
			if !ok {
				return
			}
			r.mu.Lock()
			if r.closed || gen != r.sessionGen || r.host != host || r.game == nil {
				r.mu.Unlock()
				return
			}
			if action.Action == "signal" {
				r.handleHostSignalLocked(action.Seat, action.Signal)
				r.mu.Unlock()
				continue
			}
			if action.Action == "rematch" {
				r.handleHostRematchVoteLocked(action.Seat)
				r.mu.Unlock()
				continue
			}
			if err := applyRemoteAction(r.game, action); err != nil {
				host.SendSystemToSeat(action.Seat, err.Error())
				r.mu.Unlock()
				continue
			}
			pushSnapshotsToClients(r.host, r.game)
			r.setMatchLocked(r.game.Snapshot(r.localSeat))
			r.mu.Unlock()
		}
	}
}

func (r *Runtime) runClientLoop(gen uint64, client *netp2p.ClientSession) {
	go func() {
		for {
			select {
			case <-client.Done():
				return
			case state, ok := <-client.StateUpdates():
				if !ok {
					return
				}
				r.mu.Lock()
				if r.closed || gen != r.sessionGen || r.client != client {
					r.mu.Unlock()
					return
				}
				// Primeiro estado da partida: o convidado sai do lobby para a
				// mesa sem precisar de ação própria. Além do snapshot
				// (mode=client_match, lobby.started=true, match presente),
				// emite match_started — o mesmo evento que o host recebe —
				// para clientes que chaveiam a transição de tela por evento.
				enteredMatch := r.mode != ModeClientMatch
				r.mode = ModeClientMatch
				r.localSeat = client.AssignedSeat()
				r.setMatchLocked(state)
				r.updateClientLobbyLocked()
				if enteredMatch {
					r.queueEventLocked(EventMatchStarted, map[string]any{
						"mode":    r.mode,
						"variant": string(state.Variant.Normalize()),
					})
				}
				r.mu.Unlock()
			}
		}
	}()

	for {
		select {
		case <-client.Done():
			return
		case ev, ok := <-client.Events():
			if !ok {
				return
			}
			if ev == netp2p.ClientEventHostLostFailover {
				r.handleClientFailover(gen, client)
				continue
			}
			if ev == netp2p.ClientEventHostShutdown {
				r.mu.Lock()
				if r.closed || gen != r.sessionGen || r.client != client {
					r.mu.Unlock()
					return
				}
				oldH, oldC := r.detachSessionLocked()
				r.queueEventLocked(EventSessionClosed, nil)
				r.mu.Unlock()
				closeSessions(oldH, oldC)
				return
			}
			r.mu.Lock()
			if r.closed || gen != r.sessionGen || r.client != client {
				r.mu.Unlock()
				return
			}
			r.queueRawNetEventLocked(ev, false)
			r.mu.Unlock()
		}
	}
}

func (r *Runtime) handleClientFailover(gen uint64, client *netp2p.ClientSession) {
	fs := client.FailoverState()
	if !fs.Ready {
		r.mu.Lock()
		if !r.closed && gen == r.sessionGen && r.client == client {
			r.failLocked("failover_unavailable", errors.New("estado insuficiente para failover automático"))
		}
		r.mu.Unlock()
		return
	}
	targetSeat := selectFailoverSeat(fs)
	if targetSeat < 0 {
		r.mu.Lock()
		if !r.closed && gen == r.sessionGen && r.client == client {
			r.failLocked("failover_unavailable", errors.New("não foi possível eleger novo host"))
		}
		r.mu.Unlock()
		return
	}
	inv := fs.Invite
	hostAddr := strings.TrimSpace(fs.PeerHosts[targetSeat])
	switch strings.TrimSpace(inv.Transport) {
	case netp2p.TransportRelayQUICV2:
		inv.RelayAuthorityPeer = firstNonEmpty(hostAddr, fs.RouteHint)
	case netp2p.TransportTailnetTSNetV1:
		inv.TailnetAuthorityNode = firstNonEmpty(hostAddr, fs.RouteHint, fs.Relay.TailnetAuthority)
		if fs.Relay.TailnetServicePort > 0 {
			inv.TailnetServicePort = fs.Relay.TailnetServicePort
		}
		if fs.HandoffPort > 0 {
			inv.TailnetServicePort = fs.HandoffPort
		}
	default:
		if hostAddr == "" {
			r.mu.Lock()
			if !r.closed && gen == r.sessionGen && r.client == client {
				r.failLocked("failover_unavailable", errors.New("endereço do novo host indisponível"))
			}
			r.mu.Unlock()
			return
		}
		addr := net.JoinHostPort(hostAddr, strconv.Itoa(fs.HandoffPort))
		inv.Addr = addr
	}

	if fs.AssignedSeat == targetSeat {
		rotatedSnap, err := netp2p.RotateFailoverSnapshot(*fs.FullState, targetSeat)
		if err != nil {
			r.mu.Lock()
			if !r.closed && gen == r.sessionGen && r.client == client {
				r.failLocked("failover_rotate_failed", err)
			}
			r.mu.Unlock()
			return
		}
		rotatedSlots := netp2p.RotateSeatSlice(fs.Slots, targetSeat)
		rotatedPeers := netp2p.RotateSeatMapString(fs.PeerHosts, targetSeat, fs.NumPlayers)
		rotatedSeatIDs := netp2p.RotateSeatMapString(fs.SeatSessionIDs, targetSeat, fs.NumPlayers)
		game, err := truco.NewGameFromSnapshot(rotatedSnap)
		if err != nil {
			r.mu.Lock()
			if !r.closed && gen == r.sessionGen && r.client == client {
				r.failLocked("failover_game_failed", err)
			}
			r.mu.Unlock()
			return
		}
		host, _, err := netp2p.NewRecoveredHostSession(
			net.JoinHostPort("0.0.0.0", strconv.Itoa(fs.HandoffPort)),
			rotatedSlots[0],
			fs.NumPlayers,
			netp2p.RecoveredHostState{
				Token:                 inv.Token,
				TLSSeed:               fs.TLSSeed,
				RelayHostAdminToken:   fs.RelayHostAdminToken,
				RelayHostPeerID:       fmt.Sprintf("seat-%d", targetSeat),
				RelayEpoch:            fs.Epoch + 1,
				TailnetSessionID:      inv.TailnetSessionID,
				TailnetHostAdminToken: fs.TailnetHostAdminToken,
				TailnetNodeName:       fs.Relay.TailnetNodeName,
				TailnetServicePort:    firstNonZero(fs.Relay.TailnetServicePort, inv.TailnetServicePort, fs.HandoffPort),
				Slots:                 rotatedSlots,
				SeatSessionIDs:        rotatedSeatIDs,
				PeerHosts:             rotatedPeers,
				TableHostSeat:         0,
			},
			netp2p.HostConfig{
				Variant:               string(game.Variant()),
				HandoffPort:           fs.HandoffPort,
				AdvertiseHost:         hostAddr,
				RelayURL:              inv.RelayURL,
				RelaySPKIPin:          inv.RelaySPKIPin,
				TransportMode:         inv.Transport,
				RelaySessionID:        inv.RelaySessionID,
				RelayHostAdminToken:   fs.RelayHostAdminToken,
				TailnetCoordinatorURL: inv.TailnetCoordinatorURL,
				TailnetControlURL:     inv.TailnetControlURL,
				TailnetSessionID:      inv.TailnetSessionID,
				TailnetHostAdminToken: fs.TailnetHostAdminToken,
				TailnetNodeName:       fs.Relay.TailnetNodeName,
				TailnetServicePort:    firstNonZero(fs.Relay.TailnetServicePort, inv.TailnetServicePort, fs.HandoffPort),
				TailnetStateDir:       r.tailnetStateDir(),
			},
		)
		if err != nil {
			r.mu.Lock()
			if !r.closed && gen == r.sessionGen && r.client == client {
				r.failLocked("failover_host_failed", err)
			}
			r.mu.Unlock()
			return
		}

		r.mu.Lock()
		defer r.mu.Unlock()
		if r.closed || gen != r.sessionGen || r.client != client {
			_ = host.Close()
			return
		}
		_ = r.client.Close()
		r.client = nil
		r.host = host
		r.game = game
		r.variant = game.Variant()
		r.mode = ModeHostMatch
		r.localSeat = 0
		r.inviteKey = ""
		r.setMatchLocked(game.Snapshot(0))
		r.updateHostLobbyLocked()
		pushSnapshotsToClients(host, game)
		r.queueEventLocked(EventFailoverPromoted, map[string]any{"host_seat": 0})
		newGen := r.sessionGen
		go r.runHostEventLoop(newGen, host)
		go r.runHostActionLoop(newGen, host)
		go r.runGameTicker(newGen)
		return
	}

	var lastErr error
	for attempt := 1; attempt <= 16; attempt++ {
		r.mu.Lock()
		aborted := r.closed || gen != r.sessionGen || r.client != client
		r.mu.Unlock()
		if aborted {
			return
		}
		var newClient *netp2p.ClientSession
		var err error
		if inv.Transport == netp2p.TransportRelayQUICV2 || inv.Transport == netp2p.TransportTailnetTSNetV1 {
			rs := fs.Relay
			if inv.RelayAuthorityPeer != "" {
				rs.AuthorityPeer = inv.RelayAuthorityPeer
			}
			if inv.TailnetAuthorityNode != "" {
				rs.TailnetAuthority = inv.TailnetAuthorityNode
			}
			newClient, err = netp2p.RejoinSession(inv, fs.Name, fs.DesiredRole, fs.SessionID, 1, rs)
		} else {
			newClient, err = netp2p.RejoinSession(inv, fs.Name, fs.DesiredRole, fs.SessionID, 1)
		}
		if err == nil {
			r.mu.Lock()
			if r.closed || gen != r.sessionGen || r.client != client {
				r.mu.Unlock()
				_ = newClient.Close()
				return
			}
			oldClient := r.client
			r.client = newClient
			r.mode = ModeClientLobby
			r.localSeat = newClient.AssignedSeat()
			r.updateClientLobbyLocked()
			r.queueEventLocked(EventFailoverRejoined, map[string]any{"seat": r.localSeat})
			r.mu.Unlock()
			closeSessions(nil, oldClient)
			go r.runClientLoop(gen, newClient)
			return
		}
		lastErr = err
		if attempt < 16 {
			time.Sleep(time.Duration(minInt(attempt, 6)) * 300 * time.Millisecond)
		}
	}

	r.mu.Lock()
	var oldH *netp2p.HostSession
	var oldC *netp2p.ClientSession
	if !r.closed && gen == r.sessionGen && r.client == client {
		if lastErr == nil {
			lastErr = errors.New("falha ao reconectar ao novo host")
		}
		oldH, oldC = r.detachSessionLocked()
		r.failLocked("failover_rejoin_failed", lastErr)
		r.queueEventLocked(EventSessionClosed, nil)
	}
	r.mu.Unlock()
	closeSessions(oldH, oldC)
}

func (r *Runtime) runGameTicker(gen uint64) {
	tk := time.NewTicker(150 * time.Millisecond)
	defer tk.Stop()
	for range tk.C {
		r.mu.Lock()
		if r.closed || gen != r.sessionGen || r.game == nil {
			r.mu.Unlock()
			return
		}
		provChanged := false
		if r.mode == ModeHostMatch {
			provChanged = r.syncProvisionalCPUsLocked()
		}
		if time.Now().Before(r.nextCPUActionAfter) {
			if provChanged && r.mode == ModeHostMatch && r.host != nil {
				pushSnapshotsToClients(r.host, r.game)
			}
			r.mu.Unlock()
			continue
		}
		changed, err := r.stepCPUIfNeededLocked()
		if err != nil {
			r.failLocked("cpu_step_failed", err)
			r.nextCPUActionAfter = time.Now().Add(1 * time.Second)
			r.mu.Unlock()
			continue
		}
		if (changed || provChanged) && r.mode == ModeHostMatch && r.host != nil {
			pushSnapshotsToClients(r.host, r.game)
		}
		r.mu.Unlock()
	}
}

func (r *Runtime) syncProvisionalCPUsLocked() bool {
	if r.host == nil || r.game == nil {
		return false
	}
	connected := r.host.ConnectedSeats()
	changed := false
	snap := r.game.Snapshot(r.localSeat)
	for i := range snap.Players {
		if i == 0 || r.permanentCPUs[i] {
			continue
		}
		playerID := snap.Players[i].ID
		_, provisional := r.game.PlayerCPU(playerID)
		seatOnline := connected[i]
		if !seatOnline && !provisional {
			if r.game.SetPlayerCPU(playerID, true, true) {
				changed = true
				r.queueEventLocked(EventSystem, map[string]any{"text": fmt.Sprintf(ui.TranslateForLocale(r.activeLocale(), "online_provisional_cpu_on"), snap.Players[i].Name)})
			}
			continue
		}
		if seatOnline && provisional {
			if r.game.SetPlayerCPU(playerID, false, false) {
				changed = true
				r.queueEventLocked(EventSystem, map[string]any{"text": fmt.Sprintf(ui.TranslateForLocale(r.activeLocale(), "online_provisional_cpu_off"), snap.Players[i].Name)})
			}
		}
	}
	if changed {
		r.setMatchLocked(r.game.Snapshot(r.localSeat))
	}
	return changed
}

func (r *Runtime) stepCPUIfNeededLocked() (bool, error) {
	if r.game == nil {
		return false, nil
	}
	snap := r.game.Snapshot(r.localSeat)
	if snap.MatchFinished {
		return false, nil
	}
	isCPU, pid := r.game.IsCPUTurn()
	if !isCPU {
		return false, nil
	}
	if r.mode == ModeHostMatch && pid == 0 {
		return false, nil
	}
	act := truco.DecideCPUActionCpp(r.game, pid)
	if err := applyCPUActionToGame(r.game, pid, act); err != nil {
		return false, err
	}
	r.setMatchLocked(r.game.Snapshot(r.localSeat))
	return true, nil
}

func (r *Runtime) uiStateLocked(match *truco.Snapshot, lobby *LobbySnapshot) UIStateSnapshot {
	state := UIStateSnapshot{
		Actions: ActionSnapshot{
			LocalPlayerID:   -1,
			LocalTeam:       -1,
			CanCloseSession: r.mode != ModeIdle,
		},
	}
	if match != nil {
		localID := match.CurrentPlayerIdx
		localTeam := -1
		for _, p := range match.Players {
			if p.ID == localID {
				localTeam = p.Team
				break
			}
		}
		handActive := !match.MatchFinished && !match.CurrentHand.Finished
		maoDeOnzeRespond := handActive && match.CurrentHand.MaoDeOnzePending && match.CurrentHand.MaoDeOnzeTeam == localTeam && localTeam >= 0
		trucoRespond := handActive && match.PendingRaiseFor == localTeam && localTeam >= 0
		mustRespond := maoDeOnzeRespond || trucoRespond
		canEscalate := trucoRespond && match.PendingRaiseTo < truco.TargetPoints
		canAskNew := handActive && match.TurnPlayer == localID && match.PendingRaiseFor == -1 && !match.CurrentHand.MaoDeOnzePending && match.CanAskTruco
		canPlayCard := handActive && match.TurnPlayer == localID && match.PendingRaiseFor == -1 && !match.CurrentHand.MaoDeOnzePending
		canStartWithCPU := r.mode == ModeHostLobby && lobby != nil && !lobby.Started && len(lobby.Slots) > 0
		if canStartWithCPU {
			hasEmpty := false
			for _, s := range lobby.Slots {
				if strings.TrimSpace(s) == "" {
					hasEmpty = true
					break
				}
			}
			canStartWithCPU = hasEmpty
		}
		state.Actions = ActionSnapshot{
			LocalPlayerID:     localID,
			LocalTeam:         localTeam,
			CanPlayCard:       canPlayCard,
			CanPlayFaceDown:   canPlayCard && match.CurrentHand.Round >= 2 && !match.CurrentHand.IsMaoDeFerro,
			CanAskOrRaise:     handActive && (canAskNew || canEscalate),
			MustRespond:       mustRespond,
			CanAccept:         mustRespond,
			CanRefuse:         mustRespond,
			CanNewHand:        !match.MatchFinished && (r.mode == ModeOfflineMatch || r.mode == ModeHostMatch),
			CanStartWithCPU:   canStartWithCPU,
			CanSendSignal:     handActive && match.NumPlayers == 4 && !match.CurrentHand.IsMaoDeFerro,
			CanRequestRematch: match.MatchFinished && (r.mode == ModeOfflineMatch || r.mode == ModeHostMatch || r.mode == ModeClientMatch),
			CanCloseSession:   r.mode != ModeIdle,
		}
	}
	if lobby == nil {
		return state
	}
	if r.mode == ModeHostLobby && !lobby.Started {
		hasEmpty := false
		for _, s := range lobby.Slots {
			if strings.TrimSpace(s) == "" {
				hasEmpty = true
				break
			}
		}
		state.Actions.CanStartWithCPU = hasEmpty
	}
	state.LobbySlots = make([]LobbySlotState, 0, len(lobby.Slots))
	localIsTableHost := lobby.AssignedSeat == lobby.HostSeat
	for seat, name := range lobby.Slots {
		slot := LobbySlotState{
			Seat:        seat,
			Name:        name,
			IsEmpty:     strings.TrimSpace(name) == "",
			IsLocal:     lobby.AssignedSeat == seat,
			IsHost:      lobby.HostSeat == seat,
			IsConnected: lobby.ConnectedSeats[seat],
		}
		slot.IsOccupied = !slot.IsEmpty
		slot.IsPermanentCPU = r.permanentCPUs[seat]
		slot.IsProvisionalCPU = !slot.IsPermanentCPU && r.isSeatProvisionalCPULocked(seat)
		slot.CanVoteHost = slot.IsOccupied && !slot.IsPermanentCPU && !slot.IsLocal
		slot.CanRequestReplacement = localIsTableHost && lobby.Started && slot.IsOccupied && !slot.IsPermanentCPU && !slot.IsLocal && !slot.IsConnected
		switch {
		case slot.IsEmpty:
			slot.Status = "empty"
		case slot.IsPermanentCPU:
			slot.Status = "permanent_cpu"
		case slot.IsProvisionalCPU:
			slot.Status = "provisional_cpu"
		case slot.IsConnected:
			slot.Status = "occupied_online"
		default:
			slot.Status = "occupied_offline"
		}
		state.LobbySlots = append(state.LobbySlots, slot)
	}
	return state
}

func (r *Runtime) isSeatProvisionalCPULocked(seat int) bool {
	if r.game == nil || seat < 0 {
		return false
	}
	snap := r.game.Snapshot(r.localSeat)
	if seat >= len(snap.Players) {
		return false
	}
	_, provisional := r.game.PlayerCPU(snap.Players[seat].ID)
	return provisional
}

func decodeIntentPayload[T any](raw json.RawMessage, dest *T) error {
	if len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, dest)
}

func applyGameActionHost(game *truco.Game, playerID int, payload GameActionPayload) error {
	if game == nil {
		return errors.New("partida ausente")
	}
	switch payload.Action {
	case "play":
		if payload.FaceDown {
			return game.PlayCardFaceDown(playerID, payload.CardIndex)
		}
		return game.PlayCard(playerID, payload.CardIndex)
	case "truco":
		return requestOrRaiseTruco(game, playerID)
	case "accept":
		return respondPendingAction(game, playerID, true)
	case "refuse":
		return respondPendingAction(game, playerID, false)
	default:
		return fmt.Errorf("ação desconhecida: %s", payload.Action)
	}
}

func respondPendingAction(g *truco.Game, playerID int, accept bool) error {
	if pending, _ := g.IsMaoDeOnzePending(); pending {
		return g.RespondMaoDeOnze(playerID, accept)
	}
	return g.RespondTruco(playerID, accept)
}

func requestOrRaiseTruco(g *truco.Game, playerID int) error {
	pendingTeam := g.PendingTeamToRespond()
	if pendingTeam != -1 && g.TeamOfPlayer(playerID) == pendingTeam {
		return g.RaiseTruco(playerID)
	}
	return g.AskTruco(playerID)
}

func applyCPUActionToGame(g *truco.Game, pid int, a truco.CPUAction) error {
	switch a.Kind {
	case "ask_truco":
		return g.AskTruco(pid)
	case "raise":
		return g.RaiseTruco(pid)
	case "accept":
		return respondPendingAction(g, pid, true)
	case "refuse":
		return respondPendingAction(g, pid, false)
	case "play":
		return g.PlayCard(pid, a.CardIndex)
	case "play_facedown":
		return g.PlayCardFaceDown(pid, a.CardIndex)
	}
	return nil
}

func applyRemoteAction(game *truco.Game, a netp2p.ClientAction) error {
	switch a.Action {
	case "play":
		if a.FaceDown {
			return game.PlayCardFaceDown(a.Seat, a.CardIndex)
		}
		return game.PlayCard(a.Seat, a.CardIndex)
	case "truco":
		return requestOrRaiseTruco(game, a.Seat)
	case "accept":
		return respondPendingAction(game, a.Seat, true)
	case "refuse":
		return respondPendingAction(game, a.Seat, false)
	default:
		return fmt.Errorf("ação desconhecida: %s", a.Action)
	}
}

func pushSnapshotsToClients(host *netp2p.HostSession, game *truco.Game) {
	slots := host.Slots()
	full := game.AuthoritativeSnapshot()
	full.Logs = nil
	full.CurrentPlayerIdx = -1
	for seat := 1; seat < len(slots); seat++ {
		s := maskedSnapshotForSeat(game.Snapshot(seat), seat)
		host.SendGameStateToSeat(seat, netp2p.Message{Type: "game_state", State: &s, FullState: &full})
	}
}

func maskedSnapshotForSeat(s truco.Snapshot, seat int) truco.Snapshot {
	out := s
	out.Players = append([]truco.Player(nil), s.Players...)
	seatTeam := -1
	if seat >= 0 && seat < len(s.Players) {
		seatTeam = s.Players[seat].Team
	}
	revealPartnerMaoDeOnze := s.NumPlayers == 4 &&
		s.CurrentHand.IsMaoDeOnze &&
		!s.CurrentHand.IsMaoDeFerro &&
		seatTeam >= 0 &&
		seatTeam == s.CurrentHand.MaoDeOnzeTeam
	for i := range out.Players {
		if i == seat || (revealPartnerMaoDeOnze && out.Players[i].Team == seatTeam) {
			out.Players[i].Hand = append([]truco.Card(nil), s.Players[i].Hand...)
			continue
		}
		out.Players[i].Hand = make([]truco.Card, len(s.Players[i].Hand))
	}
	return out
}

func selectFailoverSeat(fs netp2p.ClientFailoverState) int {
	if fs.HostSeat > 0 &&
		fs.HostSeat < fs.NumPlayers &&
		fs.HostSeat < len(fs.Slots) &&
		strings.TrimSpace(fs.Slots[fs.HostSeat]) != "" &&
		strings.TrimSpace(fs.PeerHosts[fs.HostSeat]) != "" {
		return fs.HostSeat
	}
	for seat := 1; seat < fs.NumPlayers; seat++ {
		if seat >= len(fs.Slots) || strings.TrimSpace(fs.Slots[seat]) == "" {
			continue
		}
		if strings.TrimSpace(fs.PeerHosts[seat]) != "" {
			return seat
		}
	}
	return -1
}

func cloneMatchSnapshot(in truco.Snapshot) truco.Snapshot {
	out := in
	out.Players = append([]truco.Player(nil), in.Players...)
	for i := range out.Players {
		out.Players[i].Hand = append([]truco.Card(nil), in.Players[i].Hand...)
	}
	out.CurrentHand.RoundCards = append([]truco.PlayedCard(nil), in.CurrentHand.RoundCards...)
	out.CurrentHand.TrickResults = append([]int(nil), in.CurrentHand.TrickResults...)
	out.LastTrickCards = append([]truco.PlayedCard(nil), in.LastTrickCards...)
	out.TrickPiles = make([]truco.TrickPile, len(in.TrickPiles))
	for i, pile := range in.TrickPiles {
		out.TrickPiles[i] = pile
		out.TrickPiles[i].Cards = append([]truco.PlayedCard(nil), pile.Cards...)
	}
	if in.CurrentHand.TrickWins != nil {
		out.CurrentHand.TrickWins = make(map[int]int, len(in.CurrentHand.TrickWins))
		for k, v := range in.CurrentHand.TrickWins {
			out.CurrentHand.TrickWins[k] = v
		}
	}
	if in.MatchPoints != nil {
		out.MatchPoints = make(map[int]int, len(in.MatchPoints))
		for k, v := range in.MatchPoints {
			out.MatchPoints[k] = v
		}
	}
	out.Logs = append([]string(nil), in.Logs...)
	return out
}

func cloneLobbySnapshot(in LobbySnapshot) LobbySnapshot {
	out := in
	out.Slots = append([]string(nil), in.Slots...)
	if in.ConnectedSeats != nil {
		out.ConnectedSeats = make(map[int]bool, len(in.ConnectedSeats))
		for k, v := range in.ConnectedSeats {
			out.ConnectedSeats[k] = v
		}
	}
	if in.Metadata != nil {
		out.Metadata = make(map[string]any, len(in.Metadata))
		for k, v := range in.Metadata {
			out.Metadata[k] = v
		}
	}
	return out
}

func cloneError(in *AppError) *AppError {
	if in == nil {
		return nil
	}
	out := *in
	return &out
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func firstNonZero(values ...int) int {
	for _, value := range values {
		if value != 0 {
			return value
		}
	}
	return 0
}
