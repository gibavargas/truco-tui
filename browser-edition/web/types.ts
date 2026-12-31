export type LocaleCode = "pt-BR" | "en-US";

/** Rule variant: "paulista" (vira/manilha dinâmica) or "mineiro" (manilhas fixas). */
export type GameVariant = "paulista" | "mineiro";

/** CPU personality/skill preset ("aleatorio" draws a concrete profile per CPU seat). */
export type CPUProfile = "aleatorio" | "prudente" | "equilibrado" | "malandro" | "mestre";

/** 2x2 visual partner signal id. */
export type PartnerSignalId = "zap" | "copas" | "espadilha" | "picafumo" | "liso";

export interface SeriesSnapshot {
  team0_wins: number;
  team1_wins: number;
  matches_played: number;
  target_wins: number;
  rematch_votes?: number[];
  rematch_needed?: number;
}

export interface TurnTimerSnapshot {
  active: boolean;
  seat: number;
  remainingSeconds: number;
  totalSeconds: number;
}

export interface SpectatorInfo {
  code: string;
  count: number;
  closed?: boolean;
}

export interface CoreVersions {
  core_api_version: number;
  protocol_version: number;
  snapshot_schema_version: number;
}

export interface Card {
  Rank: string;
  Suit: string;
}

export interface Player {
  ID: number;
  Name: string;
  CPU: boolean;
  ProvisionalCPU?: boolean;
  Team: number;
  Hand: Card[];
}

export interface PlayedCard {
  PlayerID: number;
  Card: Card;
  FaceDown: boolean;
}

export interface TrickPile {
  Winner: number;
  Team: number;
  Round: number;
  Cards: PlayedCard[];
}

export interface HandState {
  Vira: Card;
  Manilha: string;
  Stake: number;
  TrucoByTeam: number;
  RaiseRequester: number;
  Dealer: number;
  Turn: number;
  Round: number;
  RoundStart: number;
  RoundCards: PlayedCard[];
  TrickResults: number[];
  TrickWins: Record<string, number>;
  WinnerTeam: number;
  Finished: boolean;
  PendingRaiseFor: number;
  IsMaoDeOnze?: boolean;
  IsMaoDeFerro?: boolean;
  MaoDeOnzeTeam?: number;
  MaoDeOnzePending?: boolean;
}

export interface MatchSnapshot {
  /** "paulista" | "mineiro" (capital V, as serialized by the core snapshot). */
  Variant?: GameVariant;
  CPUProfile?: CPUProfile;
  Players: Player[];
  NumPlayers: number;
  CurrentHand: HandState;
  LastTrickCards: PlayedCard[];
  TrickPiles: TrickPile[];
  MatchPoints: Record<string, number>;
  TurnPlayer: number;
  CurrentTeamTurn: number;
  Logs: string[];
  WinnerTeam: number;
  MatchFinished: boolean;
  CanAskTruco: boolean;
  PendingRaiseFor: number;
  PendingRaiseBy: number;
  PendingRaiseTo: number;
  CurrentPlayerIdx: number;
  LastTrickSeq: number;
  LastTrickTeam: number;
  LastTrickWinner: number;
  LastTrickTie: boolean;
  LastTrickRound: number;
}

export interface LobbySnapshot {
  /** Variant announced by the host; guests see it before the match starts. */
  variant?: GameVariant;
  invite_key?: string;
  slots: string[];
  assigned_seat: number;
  num_players: number;
  started: boolean;
  host_seat: number;
  connected_seats: Record<string, boolean>;
  role?: string;
  metadata?: Record<string, unknown>;
}

export interface LobbySlotState {
  seat: number;
  name?: string;
  status: string;
  is_empty: boolean;
  is_local: boolean;
  is_host: boolean;
  is_connected: boolean;
  is_occupied: boolean;
  is_provisional_cpu: boolean;
  is_permanent_cpu?: boolean;
  can_vote_host: boolean;
  can_request_replacement: boolean;
}

export interface ActionSnapshot {
  local_player_id: number;
  local_team: number;
  can_play_card: boolean;
  can_play_face_down?: boolean;
  can_ask_or_raise: boolean;
  must_respond: boolean;
  can_accept: boolean;
  can_refuse: boolean;
  can_new_hand?: boolean;
  can_start_with_cpu?: boolean;
  can_send_signal?: boolean;
  can_request_rematch?: boolean;
  can_close_session: boolean;
}

export interface UIStateSnapshot {
  lobby_slots: LobbySlotState[];
  actions: ActionSnapshot;
}

export interface AppError {
  code: string;
  message: string;
}

export interface NetworkSnapshot {
  transport?: string;
  requested_transport?: string;
  direct_path_known?: boolean;
  direct_path?: boolean;
  relay_fallback?: boolean;
  coordinator_status?: string;
  coordinator_url?: string;
  tailnet_node?: string;
  tailnet_authority?: string;
  tailnet_service_port?: number;
  fallback_reason?: string;
  supported_protocol_versions?: number[];
  negotiated_protocol_version?: number;
  seat_protocol_versions?: Record<string, number>;
  mixed_protocol_session?: boolean;
}

export interface ConnectionSnapshot {
  status: string;
  is_online: boolean;
  is_host: boolean;
  network?: NetworkSnapshot;
  last_error?: AppError;
  last_event_sequence: number;
}

export interface DiagnosticsSnapshot {
  event_backlog: number;
  replay_seed_lo?: number;
  replay_seed_hi?: number;
  event_log?: string[];
}

export interface SnapshotBundle {
  versions: CoreVersions;
  mode: string;
  locale: LocaleCode;
  /** Mirrors the current session/match variant; absent means paulista. */
  variant?: GameVariant;
  match?: MatchSnapshot;
  lobby?: LobbySnapshot;
  series?: SeriesSnapshot;
  ui: UIStateSnapshot;
  connection: ConnectionSnapshot;
  diagnostics: DiagnosticsSnapshot;
}

export interface SessionView {
  mode?: string;
  variant?: GameVariant;
  inviteKey?: string;
  numPlayers?: number;
  assignedSeat?: number;
  hostSeat?: number;
  slots?: string[];
  connected?: boolean[];
  started?: boolean;
  role?: string;
  network?: NetworkSnapshot;
  spectatorCode?: string;
  spectatorCount?: number;
}

export interface RuntimeEvent {
  kind: string;
  sequence: number;
  timestamp: string;
  payload?: Record<string, unknown>;
}

/**
 * Public matchmaking state returned under "queue" by joinPublicQueue,
 * publicQueueStatus and leavePublicQueue. Counts only — the server never
 * exposes who else is waiting.
 */
export interface PublicQueueSnapshot {
  status: "waiting" | "matched" | "failed" | "none";
  variant?: GameVariant;
  numPlayers?: number;
  position?: number;
  waitingCount?: number;
  waitedSeconds?: number;
  softTimeoutSeconds?: number;
  timedOut?: boolean;
  seat?: number;
  role?: string;
  error_code?: string;
  error?: string;
}

export interface VariantQueueCounts {
  "2": number;
  "4": number;
}

export interface PublicQueueCounts {
  paulista: VariantQueueCounts;
  mineiro: VariantQueueCounts;
}

export interface ApiResult {
  ok: boolean;
  error?: string;
  error_code?: string;
  httpStatus?: number;
  sessionId?: string;
  resumeToken?: string;
  rev?: string;
  unchanged?: boolean;
  bundle?: SnapshotBundle;
  mode?: string;
  session?: SessionView;
  events?: RuntimeEvent[];
  snapshot?: string;
  sessionClosed?: boolean;
  queue?: PublicQueueSnapshot;
  queueCounts?: PublicQueueCounts;
  turnTimer?: TurnTimerSnapshot;
  spectator?: SpectatorInfo;
}
