package netp2p

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strings"
	"time"

	"truco-tui/internal/chatguard"
	"truco-tui/internal/truco"
)

var netp2pLogger = log.New(os.Stderr, "[netp2p] ", log.LstdFlags)

const (
	protocolVersion = 2

	writeMessageDeadline = 3 * time.Second
	readMessageDeadline  = 45 * time.Second

	scannerInitialBuffer = 1024
	scannerMaxBuffer     = 16 * 1024

	maxPlayerNameLen = 32
	maxChatTextLen   = chatguard.MaxMessageLen
)

const ProtocolVersion = protocolVersion

const (
	TransportAuto           = "auto"
	TransportTCPTLS         = "tcp_tls"
	TransportInProc         = "inproc"
	TransportRelayQUICV2    = "relay_quic_v2"
	TransportTailnetTSNetV1 = "tailnet_tsnet_v1"
)

func supportedProtocolVersions() []int {
	versions := []int{protocolVersion}
	if protocolVersion > 1 {
		versions = append(versions, protocolVersion-1)
	}
	return versions
}

func SupportedProtocolVersions() []int {
	versions := supportedProtocolVersions()
	out := make([]int, len(versions))
	copy(out, versions)
	return out
}

func normalizeProtocolVersion(v int) int {
	if v != 0 {
		return v
	}
	if protocolVersion > 1 {
		return protocolVersion - 1
	}
	return protocolVersion
}

func supportsProtocolVersion(v int) bool {
	for _, supported := range supportedProtocolVersions() {
		if v == supported {
			return true
		}
	}
	return false
}

func logNetf(format string, args ...any) {
	if netp2pLogger != nil {
		netp2pLogger.Printf(format, args...)
	}
}

func closeConnWithLog(conn net.Conn, context string) {
	if conn == nil {
		return
	}
	if err := conn.Close(); err != nil {
		logNetf("close conn (%s): %v", context, err)
	}
}

// InviteKey carrega os dados mínimos para conectar a um host.
type InviteKey struct {
	Addr                  string `json:"addr,omitempty"`
	Token                 string `json:"token"`
	Fingerprint           string `json:"fingerprint,omitempty"`
	ReplaceToken          string `json:"replace_token,omitempty"`
	Transport             string `json:"transport,omitempty"` // tcp_tls|relay_quic_v2|tailnet_tsnet_v1
	TransportVersion      int    `json:"transport_version,omitempty"`
	RelayURL              string `json:"relay_url,omitempty"`
	RelaySessionID        string `json:"relay_session_id,omitempty"`
	RelaySessionToken     string `json:"relay_session_token,omitempty"`
	RelayJoinTicket       string `json:"relay_join_ticket,omitempty"`
	RelayAuthorityPeer    string `json:"relay_authority_peer,omitempty"`
	RelaySPKIPin          string `json:"relay_spki_pin,omitempty"`
	TailnetCoordinatorURL string `json:"tailnet_coordinator_url,omitempty"`
	TailnetControlURL     string `json:"tailnet_control_url,omitempty"`
	TailnetSessionID      string `json:"tailnet_session_id,omitempty"`
	TailnetJoinTicket     string `json:"tailnet_join_ticket,omitempty"`
	TailnetAuthorityNode  string `json:"tailnet_authority_node,omitempty"`
	TailnetServicePort    int    `json:"tailnet_service_port,omitempty"`
	ExpiresAt             string `json:"expires_at,omitempty"`
}

func EncodeInviteKey(k InviteKey) (string, error) {
	b, err := json.Marshal(k)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func DecodeInviteKey(s string) (InviteKey, error) {
	var k InviteKey
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return k, err
	}
	if err := json.Unmarshal(b, &k); err != nil {
		return k, err
	}
	if k.Token == "" {
		return k, errors.New("chave inválida")
	}
	k.TransportVersion = normalizeProtocolVersion(k.TransportVersion)
	if k.TransportVersion < 1 || k.TransportVersion > protocolVersion {
		return k, fmt.Errorf("chave de convite v%d não suportada; atualize para v%d", k.TransportVersion, protocolVersion)
	}
	if strings.TrimSpace(k.Fingerprint) == "" {
		return k, errors.New("chave inválida: fingerprint TLS obrigatório")
	}
	if strings.TrimSpace(k.ExpiresAt) != "" {
		exp, err := time.Parse(time.RFC3339, k.ExpiresAt)
		if err != nil {
			return k, errors.New("chave inválida: expires_at")
		}
		if time.Now().After(exp) {
			return k, errors.New("chave expirada")
		}
	}
	switch strings.TrimSpace(k.Transport) {
	case "":
		k.Transport = TransportTCPTLS
		fallthrough
	case TransportTCPTLS:
		if k.Addr == "" {
			return k, errors.New("chave inválida")
		}
	case TransportInProc:
		if strings.TrimSpace(k.Addr) == "" {
			return k, errors.New("chave inproc inválida")
		}
	case "relay_quic", TransportRelayQUICV2:
		if strings.TrimSpace(k.RelayJoinTicket) == "" {
			k.RelayJoinTicket = strings.TrimSpace(k.RelaySessionToken)
		}
		if strings.TrimSpace(k.RelayURL) == "" || strings.TrimSpace(k.RelaySessionID) == "" || strings.TrimSpace(k.RelayJoinTicket) == "" {
			return k, errors.New("chave de relay inválida")
		}
		k.Transport = TransportRelayQUICV2
	case TransportTailnetTSNetV1:
		if strings.TrimSpace(k.TailnetCoordinatorURL) == "" ||
			strings.TrimSpace(k.TailnetSessionID) == "" ||
			strings.TrimSpace(k.TailnetJoinTicket) == "" ||
			strings.TrimSpace(k.TailnetAuthorityNode) == "" ||
			k.TailnetServicePort <= 0 {
			return k, errors.New("chave tailnet inválida")
		}
	default:
		return k, errors.New("transporte de convite inválido")
	}
	return k, nil
}

// Message é o protocolo JSON linha-a-linha da sessão P2P.
//
// Tipos principais:
// - lobby: join, join_ok, lobby_update, chat
// - partida: game_start, game_action, game_state, system
// - erro: error
type Message struct {
	Type            string       `json:"type"`
	ProtocolVersion int          `json:"protocol_version,omitempty"`
	Token           string       `json:"token,omitempty"`
	Name            string       `json:"name,omitempty"`
	SessionID       string       `json:"session_id,omitempty"`
	ReplaceToken    string       `json:"replace_token,omitempty"`
	DesiredRole     string       `json:"desired_role,omitempty"` // partner|opponent|auto
	AdvertiseHost   string       `json:"advertise_host,omitempty"`
	Text            string       `json:"text,omitempty"`
	Slots           []string     `json:"slots,omitempty"`
	ConnectedSeats  map[int]bool `json:"connected_seats,omitempty"`
	Assigned        int          `json:"assigned"`
	NumPlayers      int          `json:"num_players,omitempty"`
	Started         bool         `json:"started,omitempty"`
	// Variant é aditivo/opcional ("paulista"/"mineiro"); ausência = paulista.
	// Vai em join_ok, lobby_update e game_start para o convidado conhecer a
	// variante já no lobby; na partida a fonte autoritativa é o snapshot.
	Variant       string      `json:"variant,omitempty"`
	CPUSeats      []bool      `json:"cpu_seats,omitempty"`
	Signal        string      `json:"signal,omitempty"`
	SignalCaught  bool        `json:"signal_caught,omitempty"`
	SignalSeat    int         `json:"signal_seat,omitempty"`
	RematchVotes  []int       `json:"rematch_votes,omitempty"`
	SeriesScore   map[int]int `json:"series_score,omitempty"`
	SeriesMatches int         `json:"series_matches,omitempty"`
	InviteKey     string      `json:"invite_key,omitempty"`
	Error         string      `json:"error,omitempty"`

	// Campos de ação de partida (cliente -> host).
	Action        string `json:"action,omitempty"` // play|truco|accept|refuse
	CardIndex     int    `json:"card_index"`
	FaceDown      bool   `json:"face_down,omitempty"`
	ActionSeq     uint64 `json:"action_seq,omitempty"`
	PQAuthTag     string `json:"pq_auth_tag,omitempty"`
	PQEncapKey    string `json:"pq_encap_key,omitempty"`
	PQCiphertext  string `json:"pq_ciphertext,omitempty"`
	HostCandidate int    `json:"host_candidate,omitempty"`
	TargetSeat    int    `json:"target_seat,omitempty"`

	// Estado de partida (host -> clientes).
	State                 *truco.Snapshot `json:"state,omitempty"`
	FullState             *truco.Snapshot `json:"full_state,omitempty"`
	HostSeat              int             `json:"host_seat"`
	HandoffPort           int             `json:"handoff_port,omitempty"`
	PeerHosts             map[int]string  `json:"peer_hosts,omitempty"`
	SeatSessionIDs        map[int]string  `json:"seat_session_ids,omitempty"`
	TLSSeed               string          `json:"tls_seed,omitempty"`
	Epoch                 int             `json:"epoch,omitempty"`
	AuthorityFingerprint  string          `json:"authority_fingerprint,omitempty"`
	RouteHint             string          `json:"route_hint,omitempty"`
	RelayHostAdminToken   string          `json:"relay_host_admin_token,omitempty"`
	TailnetCoordinatorURL string          `json:"tailnet_coordinator_url,omitempty"`
	TailnetControlURL     string          `json:"tailnet_control_url,omitempty"`
	TailnetSessionID      string          `json:"tailnet_session_id,omitempty"`
	TailnetAuthorityNode  string          `json:"tailnet_authority_node,omitempty"`
	TailnetNodeName       string          `json:"tailnet_node_name,omitempty"`
	TailnetServicePort    int             `json:"tailnet_service_port,omitempty"`
	TailnetHostAdminToken string          `json:"tailnet_host_admin_token,omitempty"`

	// Heartbeat opcional para monitorar conectividade.
	HeartbeatUnix int64 `json:"heartbeat_unix,omitempty"`
}

func writeMessage(conn net.Conn, msg Message) error {
	if msg.ProtocolVersion == 0 {
		msg.ProtocolVersion = protocolVersion
	}
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	payload := append(b, '\n')
	if len(payload) > scannerMaxBuffer {
		return errors.New("mensagem excede limite")
	}
	if err := conn.SetWriteDeadline(time.Now().Add(writeMessageDeadline)); err != nil {
		return err
	}
	for len(payload) > 0 {
		n, werr := conn.Write(payload)
		if werr != nil {
			err = werr
			break
		}
		payload = payload[n:]
	}
	_ = conn.SetWriteDeadline(time.Time{})
	return err
}

func newConnReader(conn net.Conn) *bufio.Reader {
	return bufio.NewReaderSize(conn, scannerInitialBuffer)
}

func readMessage(conn net.Conn, reader *bufio.Reader) (Message, error) {
	var msg Message
	if err := conn.SetReadDeadline(time.Now().Add(readMessageDeadline)); err != nil {
		return msg, err
	}
	defer func() {
		_ = conn.SetReadDeadline(time.Time{})
	}()
	line, isPrefix, err := reader.ReadLine()
	if isPrefix {
		// Line exceeds bufio buffer; read additional chunks up to the hard limit.
		full := append([]byte(nil), line...)
		for isPrefix {
			if len(full) > scannerMaxBuffer {
				return msg, errors.New("mensagem excede limite")
			}
			line, isPrefix, err = reader.ReadLine()
			if err != nil {
				break
			}
			full = append(full, line...)
		}
		line = full
	}
	if err != nil {
		if errors.Is(err, io.EOF) && len(line) == 0 {
			return msg, errors.New("conexão encerrada")
		}
		if !errors.Is(err, io.EOF) {
			return msg, err
		}
		if len(line) == 0 {
			return msg, err
		}
	}
	if len(line) > scannerMaxBuffer {
		return msg, errors.New("mensagem excede limite")
	}
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return msg, errors.New("mensagem vazia")
	}
	if err := json.Unmarshal(line, &msg); err != nil {
		return msg, err
	}
	return msg, nil
}

func normalizeName(name string) (string, error) {
	name = chatguard.SanitizeName(name)
	if name == "" {
		return "", errors.New("nome vazio")
	}
	if len([]rune(name)) > maxPlayerNameLen {
		return "", fmt.Errorf("nome muito longo (máx %d)", maxPlayerNameLen)
	}
	return name, nil
}

func normalizeChatText(text string) (string, error) {
	return chatguard.ValidateText(text)
}

func normalizeDesiredRole(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "partner", "opponent", "auto":
		return strings.ToLower(strings.TrimSpace(role))
	default:
		return "auto"
	}
}

func validateGameAction(action string, cardIndex int) error {
	switch action {
	case "play":
		if cardIndex < 0 || cardIndex > 2 {
			return errors.New("índice de carta inválido")
		}
		return nil
	case "truco", "accept", "refuse":
		return nil
	default:
		return errors.New("ação inválida")
	}
}
