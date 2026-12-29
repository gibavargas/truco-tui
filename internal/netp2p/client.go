package netp2p

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"truco-tui/internal/chatguard"
	"truco-tui/internal/netrelay"
	"truco-tui/internal/truco"
)

// ClientSession participa de lobby/chat e da partida online.
type ClientSession struct {
	mu                  sync.Mutex
	ctx                 context.Context
	cancel              context.CancelFunc
	conn                net.Conn
	reader              *bufio.Reader
	invite              InviteKey
	sessionID           string
	desiredRole         string
	name                string
	wireProtocolVersion int
	assigned            int
	numPlayers          int
	slots               []string
	connected           map[int]bool
	events              chan string
	states              chan truco.Snapshot
	started             bool
	variant             truco.Variant
	reconnecting        bool
	reconnectDone       chan struct{}
	reconnectOK         bool
	closed              bool
	relayState          RelayReconnectState
	pqActionKey         []byte
	actionSeq           uint64
	verifiedHands       map[int]string

	failoverHostSeat              int
	failoverPort                  int
	failoverPeers                 map[int]string
	failoverSeatIDs               map[int]string
	failoverState                 *truco.Snapshot
	failoverTLSSeed               string
	failoverEpoch                 int
	failoverAuthorityFingerprint  string
	failoverRouteHint             string
	failoverRelayHostAdminToken   string
	failoverTailnetHostAdminToken string
}

type joinProtocolError struct {
	msg             string
	versionMismatch bool
}

func (e joinProtocolError) Error() string {
	return e.msg
}

var (
	clientHeartbeatInterval  = 5 * time.Second
	clientConnectAttempts    = 3
	clientReconnectAttempts  = 8
	clientReconnectBaseDelay = 500 * time.Millisecond
)

const (
	ClientEventHostLostFailover = "__HOST_LOST_FAILOVER__"
	ClientEventHostShutdown     = "__HOST_SHUTDOWN__"
)

type ClientFailoverState struct {
	Ready                 bool
	HostSeat              int
	HandoffPort           int
	PeerHosts             map[int]string
	SeatSessionIDs        map[int]string
	FullState             *truco.Snapshot
	Slots                 []string
	AssignedSeat          int
	NumPlayers            int
	Invite                InviteKey
	Name                  string
	DesiredRole           string
	SessionID             string
	TLSSeed               string
	Epoch                 int
	AuthorityFingerprint  string
	RouteHint             string
	RelayHostAdminToken   string
	TailnetHostAdminToken string
	Relay                 RelayReconnectState
}

func JoinSession(key, playerName, desiredRole string) (*ClientSession, error) {
	inv, err := DecodeInviteKey(key)
	if err != nil {
		return nil, err
	}
	name, err := normalizeName(playerName)
	if err != nil {
		return nil, err
	}
	desiredRole = normalizeDesiredRole(desiredRole)

	conn, reader, first, relayState, pqKey, err := dialAndJoin(inv, name, desiredRole, "", clientConnectAttempts, supportedProtocolVersions(), nil)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithCancel(context.Background())
	c := &ClientSession{
		ctx:                 ctx,
		cancel:              cancel,
		conn:                conn,
		reader:              reader,
		invite:              inv,
		sessionID:           first.SessionID,
		desiredRole:         desiredRole,
		name:                name,
		wireProtocolVersion: normalizeProtocolVersion(first.ProtocolVersion),
		assigned:            first.Assigned,
		numPlayers:          first.NumPlayers,
		slots:               append([]string{}, first.Slots...),
		connected:           cloneSeatBoolMap(first.ConnectedSeats),
		failoverHostSeat:    first.HostSeat,
		events:              make(chan string, 128),
		states:              make(chan truco.Snapshot, 128),
		relayState:          relayState,
		pqActionKey:         pqKey,
		started:             first.Started,
		variant:             truco.Variant(first.Variant).Normalize(),
		verifiedHands:       map[int]string{},
	}
	go c.readLoop()
	go c.heartbeatLoop()
	go c.relayHeartbeatLoop()
	return c, nil
}

func RejoinSession(inv InviteKey, playerName, desiredRole, sessionID string, attempts int, relayState ...RelayReconnectState) (*ClientSession, error) {
	name, err := normalizeName(playerName)
	if err != nil {
		return nil, err
	}
	desiredRole = normalizeDesiredRole(desiredRole)
	var cachedRelayState *RelayReconnectState
	if len(relayState) > 0 {
		cachedRelayState = &relayState[0]
	}
	conn, reader, first, relayInfo, pqKey, err := dialAndJoin(inv, name, desiredRole, sessionID, attempts, supportedProtocolVersions(), cachedRelayState)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &ClientSession{
		ctx:                 ctx,
		cancel:              cancel,
		conn:                conn,
		reader:              reader,
		invite:              inv,
		sessionID:           first.SessionID,
		desiredRole:         desiredRole,
		name:                name,
		wireProtocolVersion: normalizeProtocolVersion(first.ProtocolVersion),
		assigned:            first.Assigned,
		numPlayers:          first.NumPlayers,
		slots:               append([]string{}, first.Slots...),
		connected:           cloneSeatBoolMap(first.ConnectedSeats),
		failoverHostSeat:    first.HostSeat,
		events:              make(chan string, 128),
		states:              make(chan truco.Snapshot, 128),
		relayState:          relayInfo,
		pqActionKey:         pqKey,
		started:             first.Started,
		variant:             truco.Variant(first.Variant).Normalize(),
		verifiedHands:       map[int]string{},
	}
	go c.readLoop()
	go c.heartbeatLoop()
	go c.relayHeartbeatLoop()
	return c, nil
}

func dialAndJoin(inv InviteKey, playerName, desiredRole, sessionID string, attempts int, protocolVersions []int, relayState *RelayReconnectState) (net.Conn, *bufio.Reader, Message, RelayReconnectState, []byte, error) {
	if attempts < 1 {
		attempts = 1
	}
	if len(protocolVersions) == 0 {
		protocolVersions = supportedProtocolVersions()
	}
	var addrs []string
	if strings.TrimSpace(inv.Transport) == TransportInProc {
		addrs = []string{inv.Addr}
	} else {
		addrs = inviteDialAddrs(inv.Addr)
		if len(addrs) == 0 {
			addrs = []string{inv.Addr}
		}
	}
	var lastErr error
	for _, protocolVersionCandidate := range protocolVersions {
		if !supportsProtocolVersion(protocolVersionCandidate) {
			continue
		}
		fallbackToLower := false
		for attempt := 1; attempt <= attempts; attempt++ {
			for _, addr := range addrs {
				tryInv := inv
				tryInv.Addr = addr
				conn, reader, first, relayInfo, pqKey, err := attemptDialJoin(tryInv, playerName, desiredRole, sessionID, protocolVersionCandidate, relayState)
				if err == nil {
					return conn, reader, first, relayInfo, pqKey, nil
				}
				var protocolErr joinProtocolError
				if errors.As(err, &protocolErr) {
					if protocolErr.versionMismatch {
						lastErr = err
						fallbackToLower = true
						break
					}
					return nil, nil, Message{}, RelayReconnectState{}, nil, err
				}
				lastErr = fmt.Errorf("%s: %w", addr, err)
			}
			if fallbackToLower {
				break
			}
			if attempt < attempts {
				time.Sleep(250 * time.Millisecond)
			}
		}
		if fallbackToLower {
			continue
		}
	}

	if lastErr == nil {
		lastErr = errors.New("falha de conexão")
	}
	if attempts > 1 {
		return nil, nil, Message{}, RelayReconnectState{}, nil, fmt.Errorf("falha ao conectar após tentativas: %w", lastErr)
	}
	return nil, nil, Message{}, RelayReconnectState{}, nil, lastErr
}

func inviteDialAddrs(addr string) []string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return nil
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return []string{addr}
	}
	host = strings.TrimSpace(strings.Trim(host, "[]"))
	out := make([]string, 0, 4)
	seen := map[string]bool{}
	add := func(h string) {
		h = strings.TrimSpace(h)
		if h == "" {
			return
		}
		a := net.JoinHostPort(h, port)
		if seen[a] {
			return
		}
		seen[a] = true
		out = append(out, a)
	}

	add(host)
	switch strings.ToLower(host) {
	case "", "0.0.0.0", "::":
		add("127.0.0.1")
		add("localhost")
		add("::1")
	case "localhost":
		add("127.0.0.1")
		add("::1")
	case "127.0.0.1":
		add("localhost")
		add("::1")
	case "::1":
		add("127.0.0.1")
		add("localhost")
	}
	return out
}

func cloneSeatBoolMap(in map[int]bool) map[int]bool {
	if in == nil {
		return nil
	}
	out := make(map[int]bool, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func attemptDialJoin(inv InviteKey, playerName, desiredRole, sessionID string, protocolVersionCandidate int, relayState *RelayReconnectState) (net.Conn, *bufio.Reader, Message, RelayReconnectState, []byte, error) {
	dk, ekB64, err := generateClientMLKEM768()
	if err != nil {
		return nil, nil, Message{}, RelayReconnectState{}, nil, err
	}
	dialTimeout := 2 * time.Second
	switch strings.TrimSpace(inv.Transport) {
	case TransportRelayQUICV2:
		dialTimeout = 5 * time.Second
	case TransportTailnetTSNetV1:
		dialTimeout = 15 * time.Second
	}
	conn, relayInfo, err := dialSessionConnWithRelayState(inv, dialTimeout, playerName, desiredRole, sessionID, relayState)
	if err != nil {
		return nil, nil, Message{}, RelayReconnectState{}, nil, err
	}
	advertiseHost := ""
	if host, _, splitErr := net.SplitHostPort(conn.LocalAddr().String()); splitErr == nil {
		advertiseHost = host
	}
	reader := newConnReader(conn)
	req := Message{
		Type:            "join",
		ProtocolVersion: protocolVersionCandidate,
		Token:           inv.Token,
		Name:            playerName,
		DesiredRole:     desiredRole,
		SessionID:       sessionID,
		ReplaceToken:    inv.ReplaceToken,
		AdvertiseHost:   advertiseHost,
		PQEncapKey:      ekB64,
	}
	if relayInfo != nil && strings.TrimSpace(relayInfo.TailnetNodeName) != "" {
		req.TailnetNodeName = relayInfo.TailnetNodeName
		req.AdvertiseHost = relayInfo.TailnetNodeName
	}
	if err := writeMessage(conn, req); err != nil {
		closeConnWithLog(conn, "join send")
		return nil, nil, Message{}, RelayReconnectState{}, nil, err
	}

	first, err := readMessage(conn, reader)
	if err != nil {
		closeConnWithLog(conn, "join read")
		return nil, nil, Message{}, RelayReconnectState{}, nil, err
	}
	if first.Type == "error" {
		closeConnWithLog(conn, "join protocol error")
		return nil, nil, Message{}, RelayReconnectState{}, nil, joinProtocolError{msg: first.Error, versionMismatch: isProtocolVersionMismatchMessage(first.Error)}
	}
	if first.Type != "join_ok" {
		closeConnWithLog(conn, "join unexpected response")
		return nil, nil, Message{}, RelayReconnectState{}, nil, joinProtocolError{msg: fmt.Sprintf("resposta inesperada: %s", first.Type)}
	}
	first.ProtocolVersion = normalizeProtocolVersion(first.ProtocolVersion)
	if !supportsProtocolVersion(first.ProtocolVersion) {
		closeConnWithLog(conn, "join protocol version mismatch")
		return nil, nil, Message{}, RelayReconnectState{}, nil, joinProtocolError{
			msg:             fmt.Sprintf("versão de protocolo incompatível (host=%d, suportado=%v)", first.ProtocolVersion, supportedProtocolVersions()),
			versionMismatch: true,
		}
	}
	var pqKey []byte
	if strings.TrimSpace(first.PQCiphertext) != "" {
		sharedSecret, decErr := decapsulateClientMLKEM768(dk, strings.TrimSpace(first.PQCiphertext))
		if decErr != nil {
			closeConnWithLog(conn, "pq decapsulate failed")
			return nil, nil, Message{}, RelayReconnectState{}, nil, decErr
		}
		pqKey = derivePQActionKey(sharedSecret, inv.Token, first.SessionID)
	} else if first.ProtocolVersion >= 2 {
		closeConnWithLog(conn, "missing pq ciphertext in v2")
		return nil, nil, Message{}, RelayReconnectState{}, nil, joinProtocolError{msg: "handshake pós-quântico ausente"}
	}
	if relayInfo == nil {
		relayInfo = &RelayReconnectState{}
	}
	return conn, reader, first, *relayInfo, pqKey, nil
}

func (c *ClientSession) Events() <-chan string               { return c.events }
func (c *ClientSession) StateUpdates() <-chan truco.Snapshot { return c.states }
func (c *ClientSession) Done() <-chan struct{}               { return c.ctx.Done() }
func (c *ClientSession) AssignedSeat() int                   { return c.assigned }
func (c *ClientSession) Name() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.name
}

func (c *ClientSession) Slots() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, len(c.slots))
	copy(out, c.slots)
	return out
}

func (c *ClientSession) ConnectedSeats() map[int]bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return cloneSeatBoolMap(c.connected)
}

func (c *ClientSession) CurrentHostSeat() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.failoverHostSeat
}

func (c *ClientSession) DesiredRole() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.desiredRole
}

// Variant retorna a variante anunciada pelo host (join_ok/lobby/game_start
// ou snapshot da partida); paulista quando o host não anuncia nenhuma.
func (c *ClientSession) Variant() truco.Variant {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.variant.Normalize()
}

func (c *ClientSession) GameStarted() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.started
}

func (c *ClientSession) TransportMode() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if strings.TrimSpace(c.invite.Transport) == "" {
		return TransportTCPTLS
	}
	return c.invite.Transport
}

func (c *ClientSession) TransportDiagnostics() TransportDiagnostics {
	c.mu.Lock()
	defer c.mu.Unlock()
	selected := strings.TrimSpace(c.invite.Transport)
	if selected == "" {
		selected = TransportTCPTLS
	}
	diag := TransportDiagnostics{
		RequestedTransport: selected,
		SelectedTransport:  selected,
	}
	switch selected {
	case TransportTailnetTSNetV1:
		diag.CoordinatorStatus = "connected"
		diag.CoordinatorURL = firstNonEmpty(c.relayState.TailnetCoordinator, c.invite.TailnetCoordinatorURL)
		diag.TailnetNode = c.relayState.TailnetNodeName
		diag.TailnetAuthority = firstNonEmpty(c.relayState.TailnetAuthority, c.invite.TailnetAuthorityNode)
		diag.TailnetServicePort = firstNonZero(c.relayState.TailnetServicePort, c.invite.TailnetServicePort)
	case TransportRelayQUICV2:
		diag.DirectPathKnown = true
	default:
		diag.DirectPathKnown = true
		diag.DirectPath = true
	}
	return diag
}

func (c *ClientSession) WireProtocolVersion() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return normalizeProtocolVersion(c.wireProtocolVersion)
}

func (c *ClientSession) FailoverState() ClientFailoverState {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := ClientFailoverState{
		HostSeat:              c.failoverHostSeat,
		HandoffPort:           c.failoverPort,
		PeerHosts:             make(map[int]string, len(c.failoverPeers)),
		SeatSessionIDs:        make(map[int]string, len(c.failoverSeatIDs)),
		Slots:                 append([]string{}, c.slots...),
		AssignedSeat:          c.assigned,
		NumPlayers:            c.numPlayers,
		Invite:                c.invite,
		Name:                  c.name,
		DesiredRole:           c.desiredRole,
		SessionID:             c.sessionID,
		TLSSeed:               c.failoverTLSSeed,
		Epoch:                 c.failoverEpoch,
		AuthorityFingerprint:  c.failoverAuthorityFingerprint,
		RouteHint:             c.failoverRouteHint,
		RelayHostAdminToken:   c.failoverRelayHostAdminToken,
		TailnetHostAdminToken: c.failoverTailnetHostAdminToken,
		Relay:                 c.relayState,
	}
	for seat, host := range c.failoverPeers {
		out.PeerHosts[seat] = host
	}
	for seat, sid := range c.failoverSeatIDs {
		out.SeatSessionIDs[seat] = sid
	}
	if c.failoverState != nil {
		s := cloneSnapshot(*c.failoverState)
		out.FullState = &s
	}
	out.Ready = len(out.PeerHosts) > 0 && out.FullState != nil && len(out.Slots) == out.NumPlayers && strings.TrimSpace(out.TLSSeed) != ""
	switch strings.TrimSpace(out.Invite.Transport) {
	case TransportRelayQUICV2:
		out.Ready = out.Ready &&
			strings.TrimSpace(out.Relay.PeerID) != "" &&
			strings.TrimSpace(out.Relay.PeerCredential) != "" &&
			(strings.TrimSpace(out.Relay.QuicAddr) != "" || strings.TrimSpace(out.Relay.TCPAddr) != "")
	case TransportTailnetTSNetV1:
		out.Ready = out.Ready &&
			strings.TrimSpace(out.Relay.TailnetNodeName) != "" &&
			strings.TrimSpace(out.TailnetHostAdminToken) != "" &&
			firstNonZero(out.Relay.TailnetServicePort, out.Invite.TailnetServicePort) > 0
	}
	return out
}

func (c *ClientSession) SendChat(text string) error {
	normalized, err := normalizeChatText(text)
	if err != nil {
		return err
	}
	return c.send(Message{Type: "chat", Text: normalized})
}

func (c *ClientSession) SendGameAction(action string, cardIndex int) error {
	return c.SendGameActionWithOptions(action, cardIndex, false)
}

func (c *ClientSession) SendGameActionWithOptions(action string, cardIndex int, faceDown bool) error {
	if err := validateGameAction(action, cardIndex); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("sessão encerrada")
	}
	if c.reconnecting {
		return errors.New("reconectando ao host")
	}
	if c.conn == nil {
		return errors.New("sem conexão ativa")
	}
	var seq uint64
	var tag string
	if len(c.pqActionKey) > 0 {
		c.actionSeq++
		seq = c.actionSeq
		tag = computePQActionTag(c.pqActionKey, c.assigned, seq, action, cardIndex, faceDown)
	}
	msg := Message{
		Type:            "game_action",
		ProtocolVersion: c.wireProtocolVersion,
		Action:          action,
		CardIndex:       cardIndex,
		FaceDown:        faceDown,
		ActionSeq:       seq,
		PQAuthTag:       tag,
	}
	if err := writeMessage(c.conn, msg); err != nil {
		closeConnWithLog(c.conn, "client send game action")
		return err
	}
	return nil
}

func (c *ClientSession) SendHostVote(candidateSeat int) error {
	return c.send(Message{Type: "host_vote", HostCandidate: candidateSeat})
}

func (c *ClientSession) SendSignal(signal string) error {
	return c.send(Message{Type: "partner_signal", Signal: signal})
}

func (c *ClientSession) SendRematchVote() error {
	return c.send(Message{Type: "rematch_vote"})
}

func (c *ClientSession) RequestReplacementInvite(targetSeat int) error {
	return c.send(Message{Type: "invite_request", TargetSeat: targetSeat})
}

func (c *ClientSession) send(msg Message) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("sessão encerrada")
	}
	if c.reconnecting {
		return errors.New("reconectando ao host")
	}
	if c.conn == nil {
		return errors.New("sem conexão ativa")
	}
	if msg.ProtocolVersion == 0 {
		msg.ProtocolVersion = c.wireProtocolVersion
	}
	if err := writeMessage(c.conn, msg); err != nil {
		closeConnWithLog(c.conn, "client send")
		return err
	}
	return nil
}

func (c *ClientSession) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	c.cancel()
	var err error
	if c.conn != nil {
		err = c.conn.Close()
		if err != nil {
			logNetf("close conn (client close): %v", err)
		}
	}
	c.mu.Unlock()
	return err
}

func (c *ClientSession) safeEvent(text string) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	ch := c.events
	c.mu.Unlock()
	select {
	case ch <- text:
	default:
	}
}

func (c *ClientSession) safeState(s truco.Snapshot) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	ch := c.states
	c.mu.Unlock()
	select {
	case ch <- s:
	default:
		// Mantém sempre o estado mais recente caso o consumidor esteja atrasado.
		select {
		case <-ch:
		default:
		}
		select {
		case ch <- s:
		default:
		}
	}
}

func (c *ClientSession) reconnectBackoff(attempt int) time.Duration {
	d := time.Duration(attempt) * clientReconnectBaseDelay
	if d > 4*time.Second {
		return 4 * time.Second
	}
	return d
}

func (c *ClientSession) tryReconnect() bool {
	if c.ctx.Err() != nil {
		return false
	}

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return false
	}
	if c.reconnecting {
		waitCh := c.reconnectDone
		c.mu.Unlock()
		if waitCh == nil {
			return false
		}
		select {
		case <-waitCh:
			c.mu.Lock()
			ok := c.reconnectOK && !c.closed
			c.mu.Unlock()
			return ok
		case <-c.ctx.Done():
			return false
		}
	}
	c.reconnecting = true
	doneCh := make(chan struct{})
	c.reconnectDone = doneCh
	c.reconnectOK = false
	inv := c.invite
	name := c.name
	role := c.desiredRole
	sessionID := c.sessionID
	relayState := c.relayState
	oldConn := c.conn
	c.conn = nil
	c.reader = nil
	c.mu.Unlock()

	finishReconnect := func(ok bool) bool {
		c.mu.Lock()
		c.reconnecting = false
		c.reconnectOK = ok
		if c.reconnectDone == doneCh {
			close(doneCh)
			c.reconnectDone = nil
		}
		c.mu.Unlock()
		return ok
	}

	closeConnWithLog(oldConn, "client reconnect begin")
	c.safeEvent("Conexão perdida. Tentando reconectar...")

	for attempt := 1; attempt <= clientReconnectAttempts; attempt++ {
		if c.ctx.Err() != nil {
			break
		}
		useRelayState := relayState
		if strings.TrimSpace(inv.Transport) != TransportRelayQUICV2 && strings.TrimSpace(inv.Transport) != TransportTailnetTSNetV1 {
			useRelayState = RelayReconnectState{}
		}
		var relayArg *RelayReconnectState
		if strings.TrimSpace(useRelayState.PeerID) != "" && strings.TrimSpace(useRelayState.PeerCredential) != "" &&
			(strings.TrimSpace(useRelayState.QuicAddr) != "" || strings.TrimSpace(useRelayState.TCPAddr) != "") {
			relayArg = &useRelayState
		}
		if strings.TrimSpace(useRelayState.TailnetNodeName) != "" && strings.TrimSpace(useRelayState.TailnetAuthority) != "" {
			relayArg = &useRelayState
		}
		conn, reader, first, relayInfo, pqKey, err := dialAndJoin(inv, name, role, sessionID, 1, protocolVersionCandidates(c.wireProtocolVersion), relayArg)
		if err == nil {
			c.mu.Lock()
			if c.closed {
				c.mu.Unlock()
				closeConnWithLog(conn, "client reconnect canceled")
				return finishReconnect(false)
			}
			c.conn = conn
			c.reader = reader
			c.wireProtocolVersion = normalizeProtocolVersion(first.ProtocolVersion)
			c.assigned = first.Assigned
			c.numPlayers = first.NumPlayers
			if first.Started {
				c.started = true
			}
			if strings.TrimSpace(first.SessionID) != "" {
				c.sessionID = first.SessionID
			}
			if len(first.Slots) > 0 {
				c.slots = append([]string{}, first.Slots...)
			}
			c.connected = cloneSeatBoolMap(first.ConnectedSeats)
			if first.HostSeat >= 0 {
				c.failoverHostSeat = first.HostSeat
			}
			c.relayState = relayInfo
			c.pqActionKey = pqKey
			c.actionSeq = 0
			c.mu.Unlock()
			c.safeEvent("Reconectado ao host.")
			return finishReconnect(true)
		}
		if attempt < clientReconnectAttempts {
			select {
			case <-time.After(c.reconnectBackoff(attempt)):
			case <-c.ctx.Done():
				return finishReconnect(false)
			}
		}
	}

	return finishReconnect(false)
}

func (c *ClientSession) readLoop() {
	for {
		select {
		case <-c.ctx.Done():
			return
		default:
		}

		c.mu.Lock()
		conn := c.conn
		reader := c.reader
		reconnecting := c.reconnecting
		c.mu.Unlock()
		if reconnecting {
			select {
			case <-time.After(60 * time.Millisecond):
			case <-c.ctx.Done():
				return
			}
			continue
		}
		if reader == nil {
			if c.tryReconnect() {
				continue
			}
			c.safeEvent("Conexão encerrada. Não foi possível reconectar.")
			c.safeEvent(ClientEventHostLostFailover)
			_ = c.Close()
			return
		}

		msg, err := readMessage(conn, reader)
		if err != nil {
			if c.ctx.Err() != nil {
				return
			}
			if c.tryReconnect() {
				continue
			}
			c.safeEvent("Conexão encerrada. Não foi possível reconectar.")
			c.safeEvent(ClientEventHostLostFailover)
			_ = c.Close()
			return
		}

		switch msg.Type {
		case "chat":
			name := chatguard.SanitizeName(msg.Name)
			text := chatguard.SanitizeDisplay(msg.Text)
			if text == "" {
				continue
			}
			c.safeEvent(fmt.Sprintf("[chat] %s: %s", name, text))
		case "lobby_update":
			c.mu.Lock()
			if msg.Variant != "" {
				c.variant = truco.Variant(msg.Variant).Normalize()
			}
			c.slots = append([]string{}, msg.Slots...)
			c.connected = cloneSeatBoolMap(msg.ConnectedSeats)
			if msg.HostSeat >= 0 {
				c.failoverHostSeat = msg.HostSeat
			}
			c.mu.Unlock()
			c.safeEvent("Lobby atualizado.")
		case "game_start":
			c.mu.Lock()
			c.started = true
			if msg.Variant != "" {
				c.variant = truco.Variant(msg.Variant).Normalize()
			}
			if len(msg.Slots) > 0 {
				c.slots = append([]string{}, msg.Slots...)
			}
			c.connected = cloneSeatBoolMap(msg.ConnectedSeats)
			if msg.HostSeat >= 0 {
				c.failoverHostSeat = msg.HostSeat
			}
			c.mu.Unlock()
			c.safeEvent("Partida iniciada pelo host.")
		case "game_state":
			want := normalizeFingerprint(c.invite.Fingerprint)
			fp := strings.TrimSpace(msg.AuthorityFingerprint)
			if fp == "" && c.wireProtocolVersion >= 2 {
				c.safeEvent("[erro] estado ignorado: fingerprint da autoridade ausente")
				continue
			}
			if fp != "" && want != "" && normalizeFingerprint(fp) != want {
				c.safeEvent("[erro] estado ignorado: autoridade inválida")
				continue
			}
			c.mu.Lock()
			c.started = true
			if msg.State != nil && msg.State.Variant != "" {
				c.variant = msg.State.Variant.Normalize()
			}
			if msg.HandoffPort > 0 {
				c.failoverPort = msg.HandoffPort
			}
			if msg.HostSeat >= 0 {
				c.failoverHostSeat = msg.HostSeat
			}
			if len(msg.PeerHosts) > 0 {
				c.failoverPeers = make(map[int]string, len(msg.PeerHosts))
				for seat, host := range msg.PeerHosts {
					c.failoverPeers[seat] = host
				}
			}
			if len(msg.SeatSessionIDs) > 0 {
				c.failoverSeatIDs = make(map[int]string, len(msg.SeatSessionIDs))
				for seat, sid := range msg.SeatSessionIDs {
					c.failoverSeatIDs[seat] = sid
				}
			}
			if msg.FullState != nil {
				s := cloneSnapshot(*msg.FullState)
				c.failoverState = &s
			}
			if strings.TrimSpace(msg.TLSSeed) != "" {
				c.failoverTLSSeed = msg.TLSSeed
			}
			if msg.Epoch > 0 {
				c.failoverEpoch = msg.Epoch
			}
			if strings.TrimSpace(msg.AuthorityFingerprint) != "" {
				c.failoverAuthorityFingerprint = msg.AuthorityFingerprint
			}
			if strings.TrimSpace(msg.RouteHint) != "" {
				c.failoverRouteHint = msg.RouteHint
				c.invite.RelayAuthorityPeer = msg.RouteHint
				c.invite.TailnetAuthorityNode = msg.RouteHint
				if c.relayState.PeerID != "" {
					c.relayState.AuthorityPeer = msg.RouteHint
				}
				if c.relayState.TailnetNodeName != "" {
					c.relayState.TailnetAuthority = msg.RouteHint
				}
			}
			if strings.TrimSpace(msg.RelayHostAdminToken) != "" {
				c.failoverRelayHostAdminToken = msg.RelayHostAdminToken
			}
			if strings.TrimSpace(msg.TailnetCoordinatorURL) != "" {
				c.invite.TailnetCoordinatorURL = msg.TailnetCoordinatorURL
			}
			if strings.TrimSpace(msg.TailnetControlURL) != "" {
				c.invite.TailnetControlURL = msg.TailnetControlURL
				c.relayState.TailnetControlURL = msg.TailnetControlURL
			}
			if strings.TrimSpace(msg.TailnetSessionID) != "" {
				c.invite.TailnetSessionID = msg.TailnetSessionID
			}
			if strings.TrimSpace(msg.TailnetAuthorityNode) != "" {
				c.invite.TailnetAuthorityNode = msg.TailnetAuthorityNode
				c.relayState.TailnetAuthority = msg.TailnetAuthorityNode
			}
			if msg.TailnetServicePort > 0 {
				c.invite.TailnetServicePort = msg.TailnetServicePort
				c.relayState.TailnetServicePort = msg.TailnetServicePort
			}
			if strings.TrimSpace(msg.TailnetHostAdminToken) != "" {
				c.failoverTailnetHostAdminToken = msg.TailnetHostAdminToken
			}
			c.mu.Unlock()
			if msg.State != nil {
				c.verifyStateAudit(*msg.State)
				c.safeState(cloneSnapshot(*msg.State))
			}
		case "partner_signal":
			caughtStr := "0"
			if msg.SignalCaught {
				caughtStr = "1"
			}
			c.safeEvent(fmt.Sprintf("[partner_signal] %d %s %s", msg.SignalSeat, msg.Signal, caughtStr))
		case "rematch_update":
			raw, _ := json.Marshal(map[string]any{
				"votes":          msg.RematchVotes,
				"series_score":   msg.SeriesScore,
				"series_matches": msg.SeriesMatches,
			})
			c.safeEvent("[rematch_update] " + string(raw))
		case "system":
			c.safeEvent("[system] " + msg.Text)
		case "replacement_invite":
			if strings.TrimSpace(msg.InviteKey) != "" {
				c.safeEvent(fmt.Sprintf("[replacement_invite] %d %s", msg.TargetSeat, strings.TrimSpace(msg.InviteKey)))
			}
		case "error":
			c.safeEvent("[erro] " + msg.Error)
		case "shutdown":
			c.safeEvent("[system] " + msg.Text)
			c.safeEvent(ClientEventHostShutdown)
			_ = c.Close()
			return
		case "ping":
			if err := c.send(Message{Type: "pong", HeartbeatUnix: time.Now().Unix()}); err != nil {
				if c.tryReconnect() {
					continue
				}
				c.safeEvent("Conexão encerrada. Não foi possível reconectar.")
				c.safeEvent(ClientEventHostLostFailover)
				_ = c.Close()
				return
			}
		case "pong":
			// keepalive ack
		}
	}
}

func protocolVersionCandidates(preferred int) []int {
	preferred = normalizeProtocolVersion(preferred)
	if !supportsProtocolVersion(preferred) {
		return supportedProtocolVersions()
	}
	candidates := []int{preferred}
	for _, supported := range supportedProtocolVersions() {
		if supported == preferred {
			continue
		}
		candidates = append(candidates, supported)
	}
	return candidates
}

func isProtocolVersionMismatchMessage(msg string) bool {
	msg = strings.ToLower(strings.TrimSpace(msg))
	return strings.Contains(msg, "protocolo incompatível") || (strings.Contains(msg, "protocolo") && strings.Contains(msg, "esperado"))
}

func (c *ClientSession) verifyStateAudit(snap truco.Snapshot) {
	if snap.LastHandAudit != nil && snap.LastHandAudit.HandNumber > 0 && snap.LastHandAudit.Reveal != nil {
		c.verifySingleHandAudit(*snap.LastHandAudit, snap.LastHandAudit.Reveal.PlayedCards)
	}
	if snap.HandAudit == nil || snap.HandAudit.HandNumber <= 0 || strings.TrimSpace(snap.HandAudit.Commitment) == "" {
		return
	}
	var played []truco.PlayedCard
	if snap.HandAudit.Reveal != nil {
		for _, pile := range snap.TrickPiles {
			played = append(played, pile.Cards...)
		}
		played = append(played, snap.CurrentHand.RoundCards...)
	}
	c.verifySingleHandAudit(*snap.HandAudit, played)
}

func (c *ClientSession) verifySingleHandAudit(audit truco.HandAudit, played []truco.PlayedCard) {
	if audit.HandNumber <= 0 || strings.TrimSpace(audit.Commitment) == "" {
		return
	}
	c.mu.Lock()
	if c.verifiedHands == nil {
		c.verifiedHands = map[int]string{}
	}
	prev, seen := c.verifiedHands[audit.HandNumber]
	if !seen {
		c.verifiedHands[audit.HandNumber] = audit.Commitment
		prev = audit.Commitment
	}
	c.mu.Unlock()

	if prev != audit.Commitment {
		c.safeEvent(fmt.Sprintf("[anticheat] ALERTA: compromisso SHA3-512 da mão %d foi alterado pelo host!", audit.HandNumber))
		return
	}
	if audit.Reveal == nil {
		return
	}
	if err := truco.VerifyHandAudit(prev, audit, played); err != nil {
		c.safeEvent(fmt.Sprintf("[anticheat] ALERTA: violação pós-quântica na mão %d: %v", audit.HandNumber, err))
	}
}

func (c *ClientSession) heartbeatLoop() {
	tk := time.NewTicker(clientHeartbeatInterval)
	defer tk.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-tk.C:
			c.mu.Lock()
			reconnecting := c.reconnecting
			c.mu.Unlock()
			if reconnecting {
				continue
			}
			if err := c.send(Message{Type: "ping", HeartbeatUnix: time.Now().Unix()}); err != nil {
				if c.ctx.Err() != nil {
					return
				}
				if c.tryReconnect() {
					continue
				}
				c.safeEvent("Conexão encerrada. Não foi possível reconectar.")
				c.safeEvent(ClientEventHostLostFailover)
				_ = c.Close()
				return
			}
		}
	}
}

func (c *ClientSession) relayHeartbeatLoop() {
	tk := time.NewTicker(5 * time.Minute)
	defer tk.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-tk.C:
		}
		c.mu.Lock()
		inv := c.invite
		rs := c.relayState
		epoch := c.failoverEpoch
		closed := c.closed
		c.mu.Unlock()
		if closed || strings.TrimSpace(inv.Transport) != TransportRelayQUICV2 {
			continue
		}
		if strings.TrimSpace(inv.RelayURL) == "" || strings.TrimSpace(inv.RelaySessionID) == "" ||
			strings.TrimSpace(rs.PeerID) == "" || strings.TrimSpace(rs.PeerCredential) == "" {
			continue
		}
		_ = netrelay.Heartbeat(inv.RelayURL, relaySecurityFromInvite(inv), netrelay.HeartbeatRequest{
			SessionID:      inv.RelaySessionID,
			PeerID:         rs.PeerID,
			PeerCredential: rs.PeerCredential,
			Epoch:          epoch,
		})
	}
}
