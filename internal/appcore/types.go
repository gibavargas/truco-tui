package appcore

import (
	"encoding/json"

	"truco-tui/internal/truco"
)

const (
	CoreAPIVersion      = 1
	SnapshotSchemaMajor = 2
)

const (
	LocalePTBR = "pt-BR"
	LocaleENUS = "en-US"
)

const (
	ModeIdle         = "idle"
	ModeHostLobby    = "host_lobby"
	ModeClientLobby  = "client_lobby"
	ModeOfflineMatch = "offline_match"
	ModeHostMatch    = "host_match"
	ModeClientMatch  = "client_match"
)

const (
	IntentSetLocale                = "set_locale"
	IntentNewOfflineGame           = "new_offline_game"
	IntentNewHand                  = "new_hand"
	IntentCreateHostSession        = "create_host_session"
	IntentJoinSession              = "join_session"
	IntentStartHostedMatch         = "start_hosted_match"
	IntentGameAction               = "game_action"
	IntentTick                     = "tick"
	IntentSendChat                 = "send_chat"
	IntentVoteHost                 = "vote_host"
	IntentRequestReplacementInvite = "request_replacement_invite"
	IntentRequestRematch           = "request_rematch"
	IntentSendSignal               = "send_signal"
	IntentCloseSession             = "close_session"
)

const (
	EventChat              = "chat"
	EventClientJoined      = "client_joined"
	EventError             = "error"
	EventFailoverPromoted  = "failover_promoted"
	EventFailoverRejoined  = "failover_rejoined"
	EventHostCreated       = "host_created"
	EventLobbyUpdated      = "lobby_updated"
	EventLocaleChanged     = "locale_changed"
	EventMatchStarted      = "match_started"
	EventMatchUpdated      = "match_updated"
	EventPartnerSignal     = "partner_signal"
	EventRematchUpdated    = "rematch_updated"
	EventReplacementInvite = "replacement_invite"
	EventSessionClosed     = "session_closed"
	EventSessionReady      = "session_ready"
	EventSystem            = "system"
)

const (
	DesiredRoleAuto     = "auto"
	DesiredRolePartner  = "partner"
	DesiredRoleOpponent = "opponent"
)

// Variantes de regras aceitas nos payloads de criação. Ausência do campo
// "variant" significa VariantPaulista (compatibilidade com clientes antigos).
const (
	VariantPaulista = string(truco.VariantPaulista) // "paulista"
	VariantMineiro  = string(truco.VariantMineiro)  // "mineiro"
)

var (
	supportedLocales = []string{
		LocalePTBR,
		LocaleENUS,
	}
	supportedIntentKinds = []string{
		IntentSetLocale,
		IntentNewOfflineGame,
		IntentNewHand,
		IntentCreateHostSession,
		IntentJoinSession,
		IntentStartHostedMatch,
		IntentGameAction,
		IntentTick,
		IntentSendChat,
		IntentVoteHost,
		IntentRequestReplacementInvite,
		IntentRequestRematch,
		IntentSendSignal,
		IntentCloseSession,
	}
	supportedEventKinds = []string{
		EventChat,
		EventClientJoined,
		EventError,
		EventFailoverPromoted,
		EventFailoverRejoined,
		EventHostCreated,
		EventLobbyUpdated,
		EventLocaleChanged,
		EventMatchStarted,
		EventMatchUpdated,
		EventPartnerSignal,
		EventRematchUpdated,
		EventReplacementInvite,
		EventSessionClosed,
		EventSessionReady,
		EventSystem,
	}
	supportedModes = []string{
		ModeIdle,
		ModeHostLobby,
		ModeClientLobby,
		ModeOfflineMatch,
		ModeHostMatch,
		ModeClientMatch,
	}
	supportedDesiredRoles = []string{
		DesiredRoleAuto,
		DesiredRolePartner,
		DesiredRoleOpponent,
	}
	supportedVariants = []string{
		VariantPaulista,
		VariantMineiro,
	}
)

func SupportedLocales() []string {
	return append([]string(nil), supportedLocales...)
}

func SupportedIntentKinds() []string {
	return append([]string(nil), supportedIntentKinds...)
}

func SupportedEventKinds() []string {
	return append([]string(nil), supportedEventKinds...)
}

func SupportedModes() []string {
	return append([]string(nil), supportedModes...)
}

func SupportedDesiredRoles() []string {
	return append([]string(nil), supportedDesiredRoles...)
}

func SupportedVariants() []string {
	return append([]string(nil), supportedVariants...)
}

type AppIntent struct {
	Kind    string          `json:"kind"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

type AppEvent struct {
	Kind      string      `json:"kind"`
	Sequence  int64       `json:"sequence"`
	Timestamp string      `json:"timestamp"`
	Payload   interface{} `json:"payload,omitempty"`
}

type AppError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type CoreVersions struct {
	CoreAPIVersion  int `json:"core_api_version"`
	ProtocolVersion int `json:"protocol_version"`
	SnapshotSchema  int `json:"snapshot_schema_version"`
}

type RuntimeConfig struct {
	AppDataDir        string `json:"app_data_dir,omitempty"`
	CoordinatorURL    string `json:"coordinator_url,omitempty"`
	TailnetControlURL string `json:"tailnet_control_url,omitempty"`
}

type LobbySnapshot struct {
	// Variant é a variante de regras da sessão ("paulista"/"mineiro"),
	// campo aditivo opcional; ausência = paulista.
	Variant        string         `json:"variant,omitempty"`
	InviteKey      string         `json:"invite_key,omitempty"`
	Slots          []string       `json:"slots,omitempty"`
	AssignedSeat   int            `json:"assigned_seat"`
	NumPlayers     int            `json:"num_players"`
	Started        bool           `json:"started"`
	HostSeat       int            `json:"host_seat"`
	ConnectedSeats map[int]bool   `json:"connected_seats,omitempty"`
	Role           string         `json:"role,omitempty"`
	Metadata       map[string]any `json:"metadata,omitempty"`
}

type LobbySlotState struct {
	Seat                  int    `json:"seat"`
	Name                  string `json:"name,omitempty"`
	Status                string `json:"status"`
	IsEmpty               bool   `json:"is_empty"`
	IsLocal               bool   `json:"is_local"`
	IsHost                bool   `json:"is_host"`
	IsConnected           bool   `json:"is_connected"`
	IsOccupied            bool   `json:"is_occupied"`
	IsProvisionalCPU      bool   `json:"is_provisional_cpu"`
	IsPermanentCPU        bool   `json:"is_permanent_cpu,omitempty"`
	CanVoteHost           bool   `json:"can_vote_host"`
	CanRequestReplacement bool   `json:"can_request_replacement"`
}

type ActionSnapshot struct {
	LocalPlayerID     int  `json:"local_player_id"`
	LocalTeam         int  `json:"local_team"`
	CanPlayCard       bool `json:"can_play_card"`
	CanPlayFaceDown   bool `json:"can_play_face_down"`
	CanAskOrRaise     bool `json:"can_ask_or_raise"`
	MustRespond       bool `json:"must_respond"`
	CanAccept         bool `json:"can_accept"`
	CanRefuse         bool `json:"can_refuse"`
	CanNewHand        bool `json:"can_new_hand"`
	CanStartWithCPU   bool `json:"can_start_with_cpu,omitempty"`
	CanSendSignal     bool `json:"can_send_signal,omitempty"`
	CanRequestRematch bool `json:"can_request_rematch,omitempty"`
	CanCloseSession   bool `json:"can_close_session"`
}

type SeriesSnapshot struct {
	Team0Wins     int   `json:"team0_wins"`
	Team1Wins     int   `json:"team1_wins"`
	MatchesPlayed int   `json:"matches_played"`
	TargetWins    int   `json:"target_wins"`
	RematchVotes  []int `json:"rematch_votes,omitempty"`
	RematchNeeded int   `json:"rematch_needed,omitempty"`
}

type UIStateSnapshot struct {
	LobbySlots []LobbySlotState `json:"lobby_slots,omitempty"`
	Actions    ActionSnapshot   `json:"actions"`
}

type NetworkSnapshot struct {
	Transport                 string      `json:"transport,omitempty"`
	RequestedTransport        string      `json:"requested_transport,omitempty"`
	DirectPathKnown           bool        `json:"direct_path_known,omitempty"`
	DirectPath                bool        `json:"direct_path,omitempty"`
	RelayFallback             bool        `json:"relay_fallback,omitempty"`
	CoordinatorStatus         string      `json:"coordinator_status,omitempty"`
	CoordinatorURL            string      `json:"coordinator_url,omitempty"`
	TailnetNode               string      `json:"tailnet_node,omitempty"`
	TailnetAuthority          string      `json:"tailnet_authority,omitempty"`
	TailnetServicePort        int         `json:"tailnet_service_port,omitempty"`
	FallbackReason            string      `json:"fallback_reason,omitempty"`
	SupportedProtocolVersions []int       `json:"supported_protocol_versions,omitempty"`
	NegotiatedProtocolVersion int         `json:"negotiated_protocol_version,omitempty"`
	SeatProtocolVersions      map[int]int `json:"seat_protocol_versions,omitempty"`
	MixedProtocolSession      bool        `json:"mixed_protocol_session,omitempty"`
}

type ConnectionSnapshot struct {
	Status       string           `json:"status"`
	IsOnline     bool             `json:"is_online"`
	IsHost       bool             `json:"is_host"`
	Network      *NetworkSnapshot `json:"network,omitempty"`
	LastError    *AppError        `json:"last_error,omitempty"`
	LastEventSeq int64            `json:"last_event_sequence"`
}

type DiagnosticsSnapshot struct {
	EventBacklog int      `json:"event_backlog"`
	ReplaySeedLo uint64   `json:"replay_seed_lo,omitempty"`
	ReplaySeedHi uint64   `json:"replay_seed_hi,omitempty"`
	EventLog     []string `json:"event_log,omitempty"`
}

type SnapshotBundle struct {
	Versions CoreVersions `json:"versions"`
	Mode     string       `json:"mode"`
	Locale   string       `json:"locale"`
	// Variant espelha a variante da partida/sessão atual ("paulista" por
	// padrão, inclusive sem partida). Campo aditivo opcional: clientes
	// antigos o ignoram e a ausência significa paulista. A fonte autoritativa
	// durante a partida é Match.Variant (JSON "Variant" em truco.Snapshot).
	Variant     string              `json:"variant,omitempty"`
	Match       *truco.Snapshot     `json:"match,omitempty"`
	Lobby       *LobbySnapshot      `json:"lobby,omitempty"`
	Series      *SeriesSnapshot     `json:"series,omitempty"`
	UI          UIStateSnapshot     `json:"ui"`
	Connection  ConnectionSnapshot  `json:"connection"`
	Diagnostics DiagnosticsSnapshot `json:"diagnostics"`
}

type SetLocalePayload struct {
	Locale string `json:"locale"`
}

type NewOfflineGamePayload struct {
	PlayerNames []string `json:"player_names"`
	CPUFlags    []bool   `json:"cpu_flags"`
	// Variant: "paulista" (padrão quando ausente) ou "mineiro".
	Variant    string `json:"variant,omitempty"`
	CPUProfile string `json:"cpu_profile,omitempty"`
	SeedLo     uint64 `json:"seed_lo,omitempty"`
	SeedHi     uint64 `json:"seed_hi,omitempty"`
}

type StartHostedMatchPayload struct {
	FillWithCPU bool   `json:"fill_with_cpu,omitempty"`
	CPUProfile  string `json:"cpu_profile,omitempty"`
}

type SendSignalPayload struct {
	Signal string `json:"signal"`
}

type CreateHostPayload struct {
	BindAddr string `json:"bind_addr,omitempty"`
	HostName string `json:"host_name"`
	// Variant: "paulista" (padrão quando ausente) ou "mineiro". Vale para a
	// partida hospedada; clientes recebem a variante no snapshot da partida.
	Variant           string `json:"variant,omitempty"`
	NumPlayers        int    `json:"num_players"`
	RelayURL          string `json:"relay_url,omitempty"`
	TransportMode     string `json:"transport_mode,omitempty"`
	CoordinatorURL    string `json:"coordinator_url,omitempty"`
	TailnetControlURL string `json:"tailnet_control_url,omitempty"`
}

type JoinSessionPayload struct {
	Key         string `json:"key"`
	PlayerName  string `json:"player_name"`
	DesiredRole string `json:"desired_role,omitempty"`
}

type GameActionPayload struct {
	Action    string `json:"action"`
	CardIndex int    `json:"card_index,omitempty"`
	FaceDown  bool   `json:"face_down,omitempty"`
}

type TickPayload struct {
	MaxSteps int `json:"max_steps,omitempty"`
}

type SendChatPayload struct {
	Text string `json:"text"`
}

type HostVotePayload struct {
	CandidateSeat int `json:"candidate_seat"`
}

type ReplacementInvitePayload struct {
	TargetSeat int `json:"target_seat"`
}
