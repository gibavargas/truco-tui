package netp2p

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"truco-tui/internal/chatguard"
	"truco-tui/internal/netrelay"
	"truco-tui/internal/truco"
)

// ClientAction representa uma ação de jogo enviada por um cliente remoto.
type ClientAction struct {
	Seat      int
	Action    string
	CardIndex int
	FaceDown  bool
	Signal    string
}

// HostSession gerencia lobby, chat e transporte de ações/estado da partida.
type HostSession struct {
	mu                   sync.Mutex
	ctx                  context.Context
	cancel               context.CancelFunc
	ln                   net.Listener
	relayAcceptor        *netrelay.HostAcceptor
	tailnet              *tailnetEndpoint
	cfg                  HostConfig
	tlsNotAfter          time.Time
	tlsExpiryWarned      bool
	tlsSeed              string
	token                string
	handoffPort          int
	epoch                int
	inviteBase           InviteKey
	numPlayers           int
	hostName             string
	slots                []string
	permanentCPUSeats    map[int]bool
	clients              map[int]net.Conn
	seatID               map[int]string
	seatProtocolVersions map[int]int
	seatPQKey            map[int][]byte
	seatActionSeq        map[int]uint64
	peerHosts            map[int]string
	tableHostSeat        int
	hostVotes            map[int]int
	replaceInvites       map[string]replaceInviteEntry
	acceptRate           map[string]acceptRateState
	seatRate             map[int]seatRateState
	chatGuard            *chatguard.Limiter
	lastPong             map[int]time.Time
	lastState            map[int]truco.Snapshot
	events               chan string
	actions              chan ClientAction
	closed               bool
	started              bool
}

type HostConfig struct {
	// Variant é a variante de regras da sessão ("paulista" padrão ou
	// "mineiro"), anunciada aos convidados no lobby e no game_start.
	Variant                string
	HeartbeatInterval      time.Duration
	HeartbeatTimeout       time.Duration
	ShutdownDrainWait      time.Duration
	TLSExpiryWarnBefore    time.Duration
	HandoffPort            int
	AdvertiseHost          string
	RelayURL               string
	RelaySPKIPin           string
	RequestedTransportMode string
	TransportMode          string // auto|tcp_tls|relay_quic_v2|tailnet_tsnet_v1
	FallbackReason         string
	RelaySessionID         string
	RelayHostAdminToken    string
	RelayHostPeerID        string
	RelayHostCredential    string
	RelayEpoch             int
	TailnetCoordinatorURL  string
	TailnetControlURL      string
	TailnetAuthKey         string
	TailnetStateDir        string
	TailnetNodeName        string
	TailnetSessionID       string
	TailnetJoinTicket      string
	TailnetHostAdminToken  string
	TailnetServicePort     int
	TailnetCoordinator     TailnetCoordinator
}

const (
	defaultHostHeartbeatInterval   = 5 * time.Second
	defaultHostHeartbeatTimeout    = 45 * time.Second
	defaultHostShutdownDrainWait   = 120 * time.Millisecond
	defaultHostTLSExpiryWarnBefore = 6 * time.Hour

	hostAcceptWindow         = 2 * time.Second
	hostAcceptMaxPerIPWindow = 20
	seatRateWindow           = 1 * time.Second
	seatMaxActionsPerWindow  = 12
	seatMaxChatPerWindow     = 6
	seatMaxControlPerWindow  = 4
)

type acceptRateState struct {
	windowStart time.Time
	count       int
}

type seatRateState struct {
	windowStart time.Time
	actions     int
	chat        int
	control     int
}

type replaceInviteEntry struct {
	seat      int
	expiresAt time.Time
}

func randomToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func NewHostSession(bindAddr, hostName string, numPlayers int) (*HostSession, string, error) {
	return NewHostSessionWithConfig(bindAddr, hostName, numPlayers, HostConfig{})
}

func NewHostSessionWithConfig(bindAddr, hostName string, numPlayers int, cfg HostConfig) (*HostSession, string, error) {
	if _, err := truco.ParseVariant(cfg.Variant); err != nil {
		return nil, "", err
	}
	token, err := randomToken()
	if err != nil {
		return nil, "", err
	}
	tlsSeed, err := randomTLSSeed()
	if err != nil {
		return nil, "", err
	}
	return newHostSession(bindAddr, hostName, numPlayers, token, tlsSeed, cfg)
}

type RecoveredHostState struct {
	Token                 string
	TLSSeed               string
	RelayHostAdminToken   string
	RelayHostPeerID       string
	RelayHostCredential   string
	RelayEpoch            int
	TailnetSessionID      string
	TailnetHostAdminToken string
	TailnetNodeName       string
	TailnetServicePort    int
	Slots                 []string
	SeatSessionIDs        map[int]string
	PeerHosts             map[int]string
	TableHostSeat         int
	InitialStates         map[int]truco.Snapshot
}

func NewRecoveredHostSession(bindAddr, hostName string, numPlayers int, state RecoveredHostState, cfg HostConfig) (*HostSession, string, error) {
	token := strings.TrimSpace(state.Token)
	if token == "" {
		return nil, "", errors.New("token de recuperação inválido")
	}
	tlsSeed := strings.TrimSpace(state.TLSSeed)
	if tlsSeed == "" {
		return nil, "", errors.New("seed TLS de recuperação inválido")
	}
	if len(state.Slots) != numPlayers {
		return nil, "", errors.New("slots de recuperação inválidos")
	}
	if strings.TrimSpace(cfg.RelayURL) != "" {
		cfg.RelaySessionID = strings.TrimSpace(cfg.RelaySessionID)
		cfg.RelayHostAdminToken = strings.TrimSpace(state.RelayHostAdminToken)
		if cfg.RelaySessionID == "" || cfg.RelayHostAdminToken == "" {
			return nil, "", errors.New("relay session inválida para recuperação")
		}
		cfg.RelayHostPeerID = strings.TrimSpace(state.RelayHostPeerID)
		cfg.RelayHostCredential = strings.TrimSpace(state.RelayHostCredential)
		cfg.RelayEpoch = state.RelayEpoch
	}
	if strings.TrimSpace(cfg.TransportMode) == TransportTailnetTSNetV1 {
		cfg.TailnetSessionID = strings.TrimSpace(state.TailnetSessionID)
		cfg.TailnetHostAdminToken = strings.TrimSpace(state.TailnetHostAdminToken)
		cfg.TailnetNodeName = strings.TrimSpace(state.TailnetNodeName)
		cfg.TailnetServicePort = state.TailnetServicePort
		if cfg.TailnetSessionID == "" || cfg.TailnetHostAdminToken == "" {
			return nil, "", errors.New("tailnet session inválida para recuperação")
		}
	}
	return newHostSession(bindAddr, hostName, numPlayers, token, tlsSeed, cfg, &state)
}

func newHostSession(bindAddr, hostName string, numPlayers int, token, tlsSeed string, cfg HostConfig, recovered ...*RecoveredHostState) (*HostSession, string, error) {
	if numPlayers != 2 && numPlayers != 4 {
		return nil, "", errors.New("numPlayers deve ser 2 ou 4")
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, "", errors.New("token inválido")
	}
	tlsSeed = strings.TrimSpace(tlsSeed)
	if tlsSeed == "" {
		return nil, "", errors.New("seed TLS inválido")
	}
	cfg = cfg.normalized()
	if cfg.HandoffPort == 0 {
		cfg.HandoffPort = HandoffPortForToken(token)
	}
	ctx, cancel := context.WithCancel(context.Background())
	tlsCfg, fingerprint, tlsNotAfter, err := buildTLSConfig(tlsSeed)
	if err != nil {
		cancel()
		return nil, "", err
	}
	var ln net.Listener
	var relayAcceptor *netrelay.HostAcceptor
	var tailnet *tailnetEndpoint
	inviteBase := InviteKey{
		Token:       token,
		Fingerprint: fingerprint,
		Transport:   cfg.TransportMode,
	}
	if cfg.TransportMode == TransportTailnetTSNetV1 {
		tailnet, err = startTailnetHost(ctx, cfg, hostName, numPlayers)
		if err != nil {
			cancel()
			if cfg.RequestedTransportMode == TransportAuto {
				fallbackCfg := cfg
				fallbackCfg.FallbackReason = err.Error()
				if strings.TrimSpace(fallbackCfg.RelayURL) != "" {
					fallbackCfg.TransportMode = TransportRelayQUICV2
				} else {
					fallbackCfg.TransportMode = TransportTCPTLS
				}
				return newHostSession(bindAddr, hostName, numPlayers, token, tlsSeed, fallbackCfg)
			}
			return nil, "", err
		}
		ln = tls.NewListener(tailnet.listener, tlsCfg)
		inviteBase.TransportVersion = 2
		inviteBase.TailnetCoordinatorURL = tailnet.coordinatorURL
		inviteBase.TailnetControlURL = tailnet.controlURL
		inviteBase.TailnetSessionID = tailnet.sessionID
		inviteBase.TailnetJoinTicket = firstNonEmpty(tailnet.joinTicket, cfg.TailnetJoinTicket)
		inviteBase.TailnetAuthorityNode = tailnet.authorityNode
		inviteBase.TailnetServicePort = tailnet.servicePort
		inviteBase.ExpiresAt = nonZeroTime(tailnet.expiresAt, time.Now().UTC().Add(5*time.Minute)).UTC().Format(time.RFC3339)
		cfg.TailnetCoordinatorURL = tailnet.coordinatorURL
		cfg.TailnetControlURL = tailnet.controlURL
		cfg.TailnetSessionID = tailnet.sessionID
		cfg.TailnetJoinTicket = inviteBase.TailnetJoinTicket
		cfg.TailnetHostAdminToken = tailnet.hostAdminToken
		cfg.TailnetNodeName = tailnet.nodeName
		cfg.TailnetServicePort = tailnet.servicePort
	} else if cfg.TransportMode == TransportRelayQUICV2 {
		relaySessionID := strings.TrimSpace(cfg.RelaySessionID)
		relayHostAdminToken := strings.TrimSpace(cfg.RelayHostAdminToken)
		hostPeerID := strings.TrimSpace(cfg.RelayHostPeerID)
		var hostCredential string
		epoch := cfg.RelayEpoch
		relayQUICAddr := ""
		relayTCPAddr := ""
		relaySec := relayClientSecurity(cfg.RelayURL, cfg.RelaySPKIPin)
		if relaySessionID == "" || relayHostAdminToken == "" {
			createResp, createErr := netrelay.CreateSession(cfg.RelayURL, relaySec, netrelay.CreateSessionRequest{
				HostIdentity: hostName,
				NumPlayers:   numPlayers,
			})
			if createErr != nil {
				cancel()
				return nil, "", createErr
			}
			relaySessionID = createResp.SessionID
			relayHostAdminToken = createResp.HostAdminToken
			hostPeerID = createResp.HostPeerID
			hostCredential = createResp.HostPeerCredential
			epoch = createResp.Epoch
			relayQUICAddr = createResp.QuicAddr
			relayTCPAddr = firstNonEmpty(createResp.TCPAddr, relayTCPAddrFromURL(cfg.RelayURL))
		} else {
			if hostPeerID == "" {
				hostPeerID = "seat-0"
			}
			if epoch <= 0 {
				epoch = 1
			}
			published, pubErr := netrelay.PublishAuthority(cfg.RelayURL, relaySec, netrelay.PublishAuthorityRequest{
				SessionID:      relaySessionID,
				HostAdminToken: relayHostAdminToken,
				HostPeerID:     hostPeerID,
				HostIdentity:   hostName,
				Epoch:          epoch,
			})
			if pubErr != nil {
				cancel()
				return nil, "", pubErr
			}
			hostCredential = published.HostPeerCredential
			epoch = published.Epoch
			relayQUICAddr = published.QuicAddr
			relayTCPAddr = firstNonEmpty(published.TCPAddr, relayTCPAddrFromURL(cfg.RelayURL))
		}
		if strings.TrimSpace(relayQUICAddr) == "" || isUnspecifiedHost(relayQUICAddr) {
			relayQUICAddr = relayQUICAddrFromURL(cfg.RelayURL)
		}
		if strings.TrimSpace(relayTCPAddr) == "" || isUnspecifiedHost(relayTCPAddr) {
			relayTCPAddr = relayTCPAddrFromURL(cfg.RelayURL)
		}
		relayAcceptor, err = netrelay.OpenHostAcceptor(ctx, relaySec, relayQUICAddr, relayTCPAddr, relaySessionID, hostPeerID, hostCredential)
		if err != nil {
			cancel()
			return nil, "", err
		}
		rawListener := newConnListener(relayAcceptor.Addr())
		ln = tls.NewListener(rawListener, tlsCfg)
		go func() {
			defer func() { _ = rawListener.Close() }()
			curAcceptor := relayAcceptor
			for {
				c, aerr := curAcceptor.Accept()
				if aerr == nil {
					if perr := rawListener.push(c); perr != nil {
						closeConnWithLog(c, "relay listener closed")
						return
					}
					continue
				}
				if ctx.Err() != nil {
					return
				}
				logNetf("relay acceptor error (%v); tentando re-registrar...", aerr)
				for attempt := 0; attempt < 5 && ctx.Err() == nil; attempt++ {
					select {
					case <-ctx.Done():
						return
					case <-time.After(time.Duration(attempt+1) * 500 * time.Millisecond):
					}
					nextAcc, rerr := netrelay.OpenHostAcceptor(ctx, relaySec, relayQUICAddr, relayTCPAddr, relaySessionID, hostPeerID, hostCredential)
					if rerr == nil {
						_ = curAcceptor.Close()
						curAcceptor = nextAcc
						break
					}
					if attempt == 4 {
						return
					}
				}
			}
		}()
		inviteBase.TransportVersion = 2
		inviteBase.RelayURL = cfg.RelayURL
		inviteBase.RelaySessionID = relaySessionID
		inviteBase.RelaySPKIPin = strings.TrimSpace(cfg.RelaySPKIPin)
		inviteBase.RelayAuthorityPeer = hostPeerID
		inviteBase.ExpiresAt = time.Now().UTC().Add(5 * time.Minute).Format(time.RFC3339)
		cfg.RelaySessionID = relaySessionID
		cfg.RelayHostAdminToken = relayHostAdminToken
		cfg.RelayHostPeerID = hostPeerID
		cfg.RelayHostCredential = hostCredential
		cfg.RelayEpoch = epoch
	} else if cfg.TransportMode == TransportInProc {
		rawLn, inprocID, lnErr := newInProcListener()
		if lnErr != nil {
			cancel()
			return nil, "", lnErr
		}
		ln = tls.NewListener(rawLn, tlsCfg)
		inviteBase.Addr = inprocID
		inviteBase.Transport = TransportInProc
		inviteBase.TransportVersion = 2
		inviteBase.ExpiresAt = time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339)
	} else {
		ln, err = tls.Listen("tcp", bindAddr, tlsCfg)
		if err != nil {
			cancel()
			return nil, "", err
		}
		listenAddr := ln.Addr().String()
		inviteAddr := buildInviteAddr(listenAddr, cfg.AdvertiseHost)
		inviteBase.Addr = inviteAddr
		inviteBase.Transport = TransportTCPTLS
		inviteBase.TransportVersion = 2
		inviteBase.ExpiresAt = time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339)
	}

	hs := &HostSession{
		ctx:                  ctx,
		cancel:               cancel,
		ln:                   ln,
		relayAcceptor:        relayAcceptor,
		tailnet:              tailnet,
		cfg:                  cfg,
		tlsNotAfter:          tlsNotAfter,
		tlsSeed:              tlsSeed,
		token:                token,
		handoffPort:          cfg.HandoffPort,
		epoch:                maxInt(1, cfg.RelayEpoch),
		inviteBase:           inviteBase,
		numPlayers:           numPlayers,
		hostName:             hostName,
		slots:                make([]string, numPlayers),
		clients:              map[int]net.Conn{},
		seatID:               map[int]string{},
		seatProtocolVersions: map[int]int{},
		seatPQKey:            map[int][]byte{},
		seatActionSeq:        map[int]uint64{},
		peerHosts:            map[int]string{},
		tableHostSeat:        0,
		hostVotes:            map[int]int{},
		replaceInvites:       map[string]replaceInviteEntry{},
		acceptRate:           map[string]acceptRateState{},
		seatRate:             map[int]seatRateState{},
		chatGuard:            chatguard.NewDefaultLimiter(),
		lastPong:             map[int]time.Time{},
		lastState:            map[int]truco.Snapshot{},
		events:               make(chan string, 128),
		actions:              make(chan ClientAction, 256),
	}
	hs.slots[0] = hostName
	if hostID, idErr := randomToken(); idErr == nil {
		hs.seatID[0] = hostID
	}
	if normalized := normalizeAdvertiseHost(cfg.AdvertiseHost); normalized != "" {
		hs.peerHosts[0] = normalized
	} else if host, _, splitErr := net.SplitHostPort(inviteBase.Addr); splitErr == nil {
		if normalized = normalizeAdvertiseHost(host); normalized != "" {
			hs.peerHosts[0] = normalized
		}
	}
	if cfg.TransportMode == TransportTailnetTSNetV1 {
		if strings.TrimSpace(cfg.TailnetNodeName) != "" {
			hs.peerHosts[0] = cfg.TailnetNodeName
		}
		hs.inviteBase.TailnetAuthorityNode = hs.peerHosts[0]
	} else if cfg.TransportMode == TransportRelayQUICV2 {
		if strings.TrimSpace(cfg.RelayHostPeerID) != "" {
			hs.peerHosts[0] = cfg.RelayHostPeerID
		} else {
			hs.peerHosts[0] = "seat-0"
		}
		hs.inviteBase.RelayAuthorityPeer = hs.peerHosts[0]
	}
	cleanupResources := func() {
		cancel()
		if relayAcceptor != nil {
			_ = relayAcceptor.Close()
		}
		if err := ln.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			logNetf("close listener (newHostSession cleanup): %v", err)
		}
		if tailnet != nil {
			tailnet.listener = nil
			_ = tailnet.Close()
		}
	}

	if cfg.TransportMode == TransportTailnetTSNetV1 && strings.TrimSpace(hs.inviteBase.TailnetJoinTicket) == "" {
		mintCtx, mintCancel := context.WithTimeout(ctx, defaultTailnetRequestTimeout)
		ticketResp, ticketErr := mintTailnetJoinTicket(mintCtx, cfg, "", "auto", 0)
		mintCancel()
		if ticketErr != nil {
			cleanupResources()
			return nil, "", ticketErr
		}
		hs.inviteBase.TailnetJoinTicket = ticketResp.JoinTicket
		hs.inviteBase.ExpiresAt = nonZeroTime(ticketResp.ExpiresAt, time.Now().UTC().Add(5*time.Minute)).UTC().Format(time.RFC3339)
	}
	if cfg.TransportMode == TransportRelayQUICV2 {
		ticketResp, ticketErr := netrelay.MintJoinTicket(cfg.RelayURL, relayClientSecurity(cfg.RelayURL, cfg.RelaySPKIPin), netrelay.MintJoinTicketRequest{
			SessionID:      cfg.RelaySessionID,
			HostAdminToken: cfg.RelayHostAdminToken,
			PlayerName:     "",
			DesiredRole:    "auto",
		})
		if ticketErr != nil {
			cleanupResources()
			return nil, "", ticketErr
		}
		hs.inviteBase.RelayJoinTicket = ticketResp.JoinTicket
		hs.inviteBase.ExpiresAt = ticketResp.ExpiresAt.UTC().Format(time.RFC3339)
	}

	key, err := EncodeInviteKey(hs.inviteBase)
	if err != nil {
		cleanupResources()
		return nil, "", err
	}

	if len(recovered) > 0 && recovered[0] != nil {
		rec := recovered[0]
		copy(hs.slots, rec.Slots)
		if hs.slots[0] == "" {
			hs.slots[0] = hostName
		}
		hs.hostName = hs.slots[0]
		hs.started = true
		hs.tableHostSeat = 0
		if rec.TableHostSeat >= 0 && rec.TableHostSeat < numPlayers {
			hs.tableHostSeat = rec.TableHostSeat
		}
		for seat := 0; seat < numPlayers; seat++ {
			if sid, ok := rec.SeatSessionIDs[seat]; ok && strings.TrimSpace(sid) != "" {
				hs.seatID[seat] = sid
				continue
			}
			if seat == 0 {
				continue
			}
			sid, sidErr := randomToken()
			if sidErr != nil {
				cleanupResources()
				return nil, "", sidErr
			}
			hs.seatID[seat] = sid
		}
		for seat, host := range rec.PeerHosts {
			if seat < 0 || seat >= numPlayers {
				continue
			}
			if normalized := normalizeAdvertiseHost(host); normalized != "" {
				hs.peerHosts[seat] = normalized
			}
		}
		for seat, snap := range rec.InitialStates {
			if seat > 0 && seat < numPlayers {
				hs.lastState[seat] = cloneSnapshot(snap)
			}
		}
	}

	go hs.acceptLoop()
	go hs.heartbeatLoop()
	go hs.relayHeartbeatLoop()
	return hs, key, nil
}

func HandoffPortForToken(token string) int {
	sum := crc32.ChecksumIEEE([]byte(token))
	return 39000 + int(sum%10000)
}

func (c HostConfig) normalized() HostConfig {
	requested := strings.TrimSpace(c.RequestedTransportMode)
	if requested == "" {
		requested = strings.TrimSpace(c.TransportMode)
	}
	if requested == "" {
		requested = TransportAuto
	}
	c.RequestedTransportMode = requested
	if c.HeartbeatInterval <= 0 {
		c.HeartbeatInterval = defaultHostHeartbeatInterval
	}
	if c.HeartbeatTimeout <= 0 {
		c.HeartbeatTimeout = defaultHostHeartbeatTimeout
	}
	if c.ShutdownDrainWait <= 0 {
		c.ShutdownDrainWait = defaultHostShutdownDrainWait
	}
	if c.TLSExpiryWarnBefore <= 0 {
		c.TLSExpiryWarnBefore = defaultHostTLSExpiryWarnBefore
	}
	switch strings.TrimSpace(c.TransportMode) {
	case "", TransportAuto:
		switch {
		case hasTailnetConfig(c):
			c.TransportMode = TransportTailnetTSNetV1
		case strings.TrimSpace(c.RelayURL) != "":
			c.TransportMode = TransportRelayQUICV2
			if c.FallbackReason == "" {
				c.FallbackReason = "coordenador tailnet não configurado; usando relay"
			}
		default:
			c.TransportMode = TransportTCPTLS
			if c.FallbackReason == "" {
				c.FallbackReason = "coordenador tailnet não configurado; usando TCP local"
			}
		}
	case "relay_quic":
		c.TransportMode = TransportRelayQUICV2
	case TransportTCPTLS, TransportInProc, TransportRelayQUICV2, TransportTailnetTSNetV1:
		// already normalized
	default:
		c.FallbackReason = "modo de transporte inválido; usando auto"
		c.TransportMode = TransportAuto
		return c.normalized()
	}
	return c
}

func (h *HostSession) Events() <-chan string        { return h.events }
func (h *HostSession) Actions() <-chan ClientAction { return h.actions }
func (h *HostSession) Done() <-chan struct{}        { return h.ctx.Done() }

func (h *HostSession) Close() error {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil
	}
	h.closed = true
	h.cancel()
	for seat, c := range h.clients {
		_ = writeMessage(c, Message{Type: "shutdown", Text: "Host encerrou a sessão.", ProtocolVersion: h.protocolVersionForSeatLocked(seat)})
	}
	h.mu.Unlock()

	// Pequena janela para o pacote de shutdown sair do buffer do SO.
	time.Sleep(h.cfg.ShutdownDrainWait)

	h.mu.Lock()
	for _, c := range h.clients {
		closeConnWithLog(c, "host close")
	}
	if h.relayAcceptor != nil {
		_ = h.relayAcceptor.Close()
	}
	if err := h.ln.Close(); err != nil {
		if !errors.Is(err, net.ErrClosed) {
			logNetf("close listener (host close): %v", err)
		}
	}
	if h.tailnet != nil {
		h.tailnet.listener = nil
		_ = h.tailnet.Close()
	}
	h.mu.Unlock()
	return nil
}

// SeatOfChatAuthor devolve o assento cujo nome (saneado como no evento de
// chat "[chat] <nome>: <texto>") é o autor informado, ou -1.
func (h *HostSession) SeatOfChatAuthor(name string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	for seat, n := range h.slots {
		if chatguard.SanitizeName(n) == name {
			return seat
		}
	}
	return -1
}

func (h *HostSession) Slots() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]string, len(h.slots))
	copy(out, h.slots)
	return out
}

func (h *HostSession) IsFull() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, s := range h.slots {
		if s == "" {
			return false
		}
	}
	return true
}

func (h *HostSession) StartGame() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.started {
		return errors.New("partida já iniciada")
	}
	for _, s := range h.slots {
		if s == "" {
			return errors.New("lobby ainda não está cheio")
		}
	}
	h.started = true
	h.broadcastLocked(Message{
		Type:           "game_start",
		Variant:        h.variantLocked(),
		Slots:          append([]string{}, h.slots...),
		ConnectedSeats: h.connectedSeatsLocked(),
		HostSeat:       h.tableHostSeat,
		NumPlayers:     h.numPlayers,
	})
	h.sendEventLocked("Partida iniciada.")
	return nil
}

// StartGameWithCPUFill fills any empty lobby seats with permanent CPU players
// and starts the match. The returned slice marks which seats are permanent CPUs.
func (h *HostSession) StartGameWithCPUFill(cpuNames []string) ([]bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.started {
		return nil, errors.New("partida já iniciada")
	}
	if h.permanentCPUSeats == nil {
		h.permanentCPUSeats = map[int]bool{}
	}
	cpuFlags := make([]bool, len(h.slots))
	for i, s := range h.slots {
		if s == "" {
			name := ""
			if i < len(cpuNames) {
				name = strings.TrimSpace(cpuNames[i])
			}
			if name == "" {
				name = fmt.Sprintf("CPU-%d", i+1)
			}
			h.slots[i] = name
			h.permanentCPUSeats[i] = true
			cpuFlags[i] = true
		} else if h.permanentCPUSeats[i] {
			cpuFlags[i] = true
		}
	}
	h.started = true
	h.broadcastLocked(Message{
		Type:           "game_start",
		Variant:        h.variantLocked(),
		Slots:          append([]string{}, h.slots...),
		ConnectedSeats: h.connectedSeatsLocked(),
		CPUSeats:       append([]bool(nil), cpuFlags...),
		HostSeat:       h.tableHostSeat,
		NumPlayers:     h.numPlayers,
	})
	h.sendEventLocked("Partida iniciada com CPUs nos assentos livres.")
	return cpuFlags, nil
}

// PermanentCPUSeats returns a copy of seats permanently assigned to CPU players.
func (h *HostSession) PermanentCPUSeats() map[int]bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make(map[int]bool, len(h.permanentCPUSeats))
	for seat, isCPU := range h.permanentCPUSeats {
		if isCPU {
			out[seat] = true
		}
	}
	return out
}

// BroadcastSignal delivers a 2x2 visual signal: full signal name to the sender's
// team, and a masked "caught" notice to opponents ONLY when outcome.Caught is true.
func (h *HostSession) BroadcastSignal(outcome truco.SignalOutcome) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for seat, conn := range h.clients {
		sameTeam := (seat % 2) == outcome.Team
		if sameTeam {
			_ = writeMessage(conn, Message{
				Type:         "partner_signal",
				SignalSeat:   outcome.SenderSeat,
				Signal:       outcome.Signal,
				SignalCaught: outcome.Caught,
			})
		} else if outcome.Caught {
			_ = writeMessage(conn, Message{
				Type:         "partner_signal",
				SignalSeat:   outcome.SenderSeat,
				Signal:       "caught",
				SignalCaught: true,
			})
		}
	}
}

// BroadcastRematchUpdate informs all connected clients of the current rematch votes/series.
func (h *HostSession) BroadcastRematchUpdate(votes []int, seriesWins map[int]int, matches int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.broadcastLocked(Message{
		Type:          "rematch_update",
		RematchVotes:  append([]int(nil), votes...),
		SeriesScore:   seriesWins,
		SeriesMatches: matches,
	})
}

// BroadcastRematchStart informs clients that a rematch has started with updated series score.
func (h *HostSession) BroadcastRematchStart(seriesWins map[int]int, matches int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	cpuFlags := make([]bool, len(h.slots))
	for i := range h.slots {
		cpuFlags[i] = h.permanentCPUSeats[i]
	}
	h.broadcastLocked(Message{
		Type:           "game_start",
		Variant:        h.variantLocked(),
		Slots:          append([]string{}, h.slots...),
		ConnectedSeats: h.connectedSeatsLocked(),
		CPUSeats:       cpuFlags,
		SeriesScore:    seriesWins,
		SeriesMatches:  matches,
		HostSeat:       h.tableHostSeat,
		NumPlayers:     h.numPlayers,
	})
}

func (h *HostSession) GameStarted() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.started
}

// Variant retorna a variante de regras anunciada pela sessão (nunca vazia).
func (h *HostSession) Variant() truco.Variant {
	return truco.Variant(h.cfg.Variant).Normalize()
}

func (h *HostSession) variantLocked() string {
	return string(truco.Variant(h.cfg.Variant).Normalize())
}

func (h *HostSession) CurrentHostSeat() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.tableHostSeat
}

func (h *HostSession) IsSeatConnected(seat int) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if seat == 0 {
		return true
	}
	_, ok := h.clients[seat]
	return ok
}

func (h *HostSession) ConnectedSeats() map[int]bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.connectedSeatsLocked()
}

func (h *HostSession) TransportMode() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if strings.TrimSpace(h.cfg.TransportMode) == "" {
		return TransportTCPTLS
	}
	return h.cfg.TransportMode
}

func (h *HostSession) TransportDiagnostics() TransportDiagnostics {
	h.mu.Lock()
	defer h.mu.Unlock()
	diag := TransportDiagnostics{
		RequestedTransport: h.cfg.RequestedTransportMode,
		SelectedTransport:  h.cfg.TransportMode,
		CoordinatorURL:     h.cfg.TailnetCoordinatorURL,
		FallbackReason:     h.cfg.FallbackReason,
	}
	if diag.RequestedTransport == "" {
		diag.RequestedTransport = diag.SelectedTransport
	}
	if diag.SelectedTransport == "" {
		diag.SelectedTransport = TransportTCPTLS
	}
	switch diag.SelectedTransport {
	case TransportTailnetTSNetV1:
		diag.CoordinatorStatus = "connected"
		diag.TailnetNode = h.cfg.TailnetNodeName
		diag.TailnetAuthority = firstNonEmpty(h.inviteBase.TailnetAuthorityNode, h.cfg.TailnetNodeName)
		diag.TailnetServicePort = h.cfg.TailnetServicePort
		if h.tailnet != nil {
			diag.CoordinatorStatus = h.tailnet.coordinatorStatus
			diag.TailnetNode = firstNonEmpty(h.tailnet.nodeName, diag.TailnetNode)
			diag.TailnetAuthority = firstNonEmpty(h.tailnet.authorityNode, diag.TailnetAuthority)
			diag.TailnetServicePort = h.tailnet.servicePort
		}
	case TransportRelayQUICV2:
		diag.DirectPathKnown = true
		diag.RelayFallback = h.cfg.RequestedTransportMode == TransportAuto
	default:
		diag.DirectPathKnown = true
		diag.DirectPath = true
		diag.RelayFallback = false
	}
	return diag
}

func (h *HostSession) SeatProtocolVersions() map[int]int {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make(map[int]int, len(h.seatProtocolVersions)+1)
	out[0] = protocolVersion
	for seat, version := range h.seatProtocolVersions {
		if supportsProtocolVersion(version) {
			out[seat] = version
		}
	}
	return out
}

func (h *HostSession) connectedSeatsLocked() map[int]bool {
	out := make(map[int]bool, len(h.clients)+1)
	out[0] = true
	for seat := range h.clients {
		out[seat] = true
	}
	return out
}

func (h *HostSession) CastHostVote(voterSeat, candidateSeat int) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.castHostVoteLocked(voterSeat, candidateSeat)
}

func (h *HostSession) RequestReplacementInvite(requesterSeat, targetSeat int) (string, error) {
	return h.createReplacementInvite(requesterSeat, targetSeat)
}

func (h *HostSession) chooseSlotLocked(role string) int {
	if h.numPlayers == 2 {
		if h.slots[1] == "" {
			return 1
		}
		return -1
	}
	partnerSlots := []int{2}
	opponentSlots := []int{1, 3}
	try := func(slots []int) int {
		for _, s := range slots {
			if s < len(h.slots) && h.slots[s] == "" {
				return s
			}
		}
		return -1
	}
	switch role {
	case "partner":
		if s := try(partnerSlots); s != -1 {
			return s
		}
		return try(opponentSlots)
	case "opponent":
		if s := try(opponentSlots); s != -1 {
			return s
		}
		return try(partnerSlots)
	default:
		for i := 1; i < len(h.slots); i++ {
			if h.slots[i] == "" {
				return i
			}
		}
		return -1
	}
}

func remoteIP(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return host
}

func normalizeAdvertiseHost(host string) string {
	host = strings.TrimSpace(host)
	if host == "" {
		return ""
	}
	if parsed, _, err := net.SplitHostPort(host); err == nil {
		host = parsed
	}
	host = strings.TrimPrefix(host, "[")
	host = strings.TrimSuffix(host, "]")
	host = strings.TrimSpace(host)
	if host == "" {
		return ""
	}
	lower := strings.ToLower(host)
	if lower == "0.0.0.0" || lower == "::" || lower == "localhost" {
		return ""
	}
	return host
}

func buildInviteAddr(listenAddr, advertiseHost string) string {
	host, port, err := net.SplitHostPort(listenAddr)
	if err != nil {
		return listenAddr
	}
	if forced := sanitizeHostLiteral(advertiseHost); forced != "" {
		return net.JoinHostPort(forced, port)
	}
	chosen := chooseInviteHost(host)
	return net.JoinHostPort(chosen, port)
}

func sanitizeHostLiteral(host string) string {
	host = strings.TrimSpace(host)
	if host == "" {
		return ""
	}
	if parsed, _, err := net.SplitHostPort(host); err == nil {
		host = parsed
	}
	host = strings.TrimPrefix(host, "[")
	host = strings.TrimSuffix(host, "]")
	return strings.TrimSpace(host)
}

func chooseInviteHost(listenHost string) string {
	listenHost = sanitizeHostLiteral(listenHost)
	if listenHost != "" && !isUnspecifiedHost(listenHost) {
		return listenHost
	}
	if detected := detectAdvertiseHost(); detected != "" {
		return detected
	}
	switch strings.ToLower(listenHost) {
	case "::":
		return "::1"
	default:
		return "127.0.0.1"
	}
}

func isUnspecifiedHost(host string) bool {
	host = sanitizeHostLiteral(host)
	if host == "" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsUnspecified()
}

func detectAdvertiseHost() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	var ipv6Candidate string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ip := interfaceAddrIP(addr)
			if ip == nil || !ip.IsGlobalUnicast() || ip.IsLoopback() || ip.IsUnspecified() {
				continue
			}
			if ip4 := ip.To4(); ip4 != nil {
				return ip4.String()
			}
			if !ip.IsLinkLocalUnicast() && ipv6Candidate == "" {
				ipv6Candidate = ip.String()
			}
		}
	}
	return ipv6Candidate
}

func parseRelayHostPort(relayURL, defaultPort string) string {
	raw := strings.TrimSpace(relayURL)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	hostname := strings.TrimSpace(u.Hostname())
	if hostname == "" {
		return ""
	}
	port := strings.TrimSpace(u.Port())
	if port == "" || port == "443" {
		port = defaultPort
	}
	return net.JoinHostPort(hostname, port)
}

func relayQUICAddrFromURL(relayURL string) string {
	return parseRelayHostPort(relayURL, "9444")
}

// relayTCPAddrFromURL deriva o endereço TCP do túnel a partir da URL https do
// relay (mesma regra de portas do relay: 443→9445, explícita mantém a porta).
func relayTCPAddrFromURL(relayURL string) string {
	return parseRelayHostPort(relayURL, "9445")
}

func relayClientSecurity(relayURL, pin string) netrelay.ClientSecurity {
	sec := netrelay.ClientSecurity{RelaySPKIPin: strings.TrimSpace(pin)}
	u, err := url.Parse(strings.TrimSpace(relayURL))
	if err == nil {
		sec.ServerName = strings.TrimSpace(u.Hostname())
	}
	return sec
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func interfaceAddrIP(addr net.Addr) net.IP {
	switch v := addr.(type) {
	case *net.IPNet:
		return v.IP
	case *net.IPAddr:
		return v.IP
	default:
		host, _, err := net.SplitHostPort(addr.String())
		if err == nil {
			return net.ParseIP(host)
		}
		return net.ParseIP(addr.String())
	}
}

type FailoverMetadata struct {
	HostSeat              int
	HandoffPort           int
	Epoch                 int
	PeerHosts             map[int]string
	SeatSessionIDs        map[int]string
	RelaySessionID        string
	RelayHostAdminToken   string
	RelayHostPeerID       string
	RelayHostCredential   string
	RelayURL              string
	RelaySPKIPin          string
	TailnetCoordinatorURL string
	TailnetControlURL     string
	TailnetSessionID      string
	TailnetHostAdminToken string
	TailnetNodeName       string
	TailnetServicePort    int
}

func (h *HostSession) FailoverMetadata() FailoverMetadata {
	h.mu.Lock()
	defer h.mu.Unlock()
	meta := FailoverMetadata{
		HostSeat:              h.tableHostSeat,
		HandoffPort:           h.handoffPort,
		Epoch:                 h.epoch,
		PeerHosts:             make(map[int]string, len(h.peerHosts)),
		SeatSessionIDs:        make(map[int]string, len(h.seatID)),
		RelaySessionID:        h.cfg.RelaySessionID,
		RelayHostAdminToken:   h.cfg.RelayHostAdminToken,
		RelayHostPeerID:       h.cfg.RelayHostPeerID,
		RelayHostCredential:   h.cfg.RelayHostCredential,
		RelayURL:              h.cfg.RelayURL,
		RelaySPKIPin:          h.cfg.RelaySPKIPin,
		TailnetCoordinatorURL: h.cfg.TailnetCoordinatorURL,
		TailnetControlURL:     h.cfg.TailnetControlURL,
		TailnetSessionID:      h.cfg.TailnetSessionID,
		TailnetHostAdminToken: h.cfg.TailnetHostAdminToken,
		TailnetNodeName:       h.cfg.TailnetNodeName,
		TailnetServicePort:    h.cfg.TailnetServicePort,
	}
	for seat, host := range h.peerHosts {
		meta.PeerHosts[seat] = host
	}
	for seat, sid := range h.seatID {
		meta.SeatSessionIDs[seat] = sid
	}
	return meta
}

func (h *HostSession) seatAddressFromConnLocked(conn net.Conn, joinAdvertise string) string {
	if normalized := normalizeAdvertiseHost(joinAdvertise); normalized != "" {
		return normalized
	}
	return normalizeAdvertiseHost(remoteIP(conn.RemoteAddr().String()))
}

func (h *HostSession) allowAcceptIPLocked(ip string) bool {
	now := time.Now()
	state := h.acceptRate[ip]
	if state.windowStart.IsZero() || now.Sub(state.windowStart) >= hostAcceptWindow {
		state.windowStart = now
		state.count = 0
	}
	state.count++
	h.acceptRate[ip] = state
	return state.count <= hostAcceptMaxPerIPWindow
}

func (h *HostSession) allowSeatMessageLocked(seat int, kind string) bool {
	now := time.Now()
	st := h.seatRate[seat]
	if st.windowStart.IsZero() || now.Sub(st.windowStart) >= seatRateWindow {
		st.windowStart = now
		st.actions = 0
		st.chat = 0
		st.control = 0
	}
	switch kind {
	case "action":
		st.actions++
		h.seatRate[seat] = st
		return st.actions <= seatMaxActionsPerWindow
	case "chat":
		st.chat++
		h.seatRate[seat] = st
		return st.chat <= seatMaxChatPerWindow
	default:
		st.control++
		h.seatRate[seat] = st
		return st.control <= seatMaxControlPerWindow
	}
}

func (h *HostSession) connectedVoterCountLocked() int {
	count := 1 // seat 0 (processo host) sempre ativo
	for range h.clients {
		count++
	}
	return count
}

func (h *HostSession) transferTableHostLocked(newSeat int, reason string) {
	if newSeat < 0 || newSeat >= h.numPlayers {
		return
	}
	if h.slots[newSeat] == "" {
		return
	}
	old := h.tableHostSeat
	h.tableHostSeat = newSeat
	h.hostVotes = map[int]int{}
	text := fmt.Sprintf("Host da mesa mudou: slot %d (%s).", newSeat+1, h.slots[newSeat])
	if reason != "" {
		text = text + " " + reason
	}
	h.broadcastLobbyLocked()
	h.broadcastLocked(Message{Type: "system", Text: text})
	h.sendEventLocked(text)
	if old != newSeat {
		logNetf("table host changed %d -> %d", old, newSeat)
	}
}

func (h *HostSession) castHostVoteLocked(voterSeat, candidateSeat int) error {
	if candidateSeat < 0 || candidateSeat >= h.numPlayers {
		return errors.New("candidato de host inválido")
	}
	if h.slots[candidateSeat] == "" {
		return errors.New("slot alvo vazio")
	}
	if voterSeat != 0 {
		if _, ok := h.clients[voterSeat]; !ok {
			return errors.New("votante desconectado")
		}
	}
	h.hostVotes[voterSeat] = candidateSeat

	votes := 0
	required := h.connectedVoterCountLocked()/2 + 1
	for seat, cand := range h.hostVotes {
		if cand != candidateSeat {
			continue
		}
		if seat == 0 {
			votes++
			continue
		}
		if _, ok := h.clients[seat]; ok {
			votes++
		}
	}
	if votes >= required {
		h.transferTableHostLocked(candidateSeat, "Transferência por votação.")
	}
	return nil
}

func (h *HostSession) maybeWarnTLSExpiryLocked(now time.Time) {
	if h.tlsExpiryWarned || h.tlsNotAfter.IsZero() {
		return
	}
	if now.Add(h.cfg.TLSExpiryWarnBefore).Before(h.tlsNotAfter) {
		return
	}
	remaining := h.tlsNotAfter.Sub(now).Round(time.Minute)
	if remaining < 0 {
		remaining = 0
	}
	text := fmt.Sprintf("Aviso: certificado TLS da sessão expira em %s. Gere novo convite se necessário.", remaining)
	h.tlsExpiryWarned = true
	h.sendEventLocked(text)
	h.broadcastLocked(Message{Type: "system", Text: text})
}

func (h *HostSession) createReplacementInvite(requesterSeat, targetSeat int) (string, error) {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return "", errors.New("sessão encerrada")
	}
	if !h.started {
		h.mu.Unlock()
		return "", errors.New("convites de reposição disponíveis apenas durante a partida")
	}
	if requesterSeat != h.tableHostSeat {
		h.mu.Unlock()
		return "", errors.New("apenas o host atual da mesa pode gerar convites de reposição")
	}
	if targetSeat <= 0 || targetSeat >= h.numPlayers {
		h.mu.Unlock()
		return "", errors.New("slot de reposição inválido")
	}
	if h.slots[targetSeat] == "" {
		h.mu.Unlock()
		return "", errors.New("slot não ocupado")
	}
	if h.permanentCPUSeats[targetSeat] {
		h.mu.Unlock()
		return "", errors.New("slot ocupado por CPU permanente")
	}
	if _, connected := h.clients[targetSeat]; connected {
		h.mu.Unlock()
		return "", errors.New("slot já está conectado")
	}
	replaceToken, err := randomToken()
	if err != nil {
		h.mu.Unlock()
		return "", err
	}
	h.replaceInvites[replaceToken] = replaceInviteEntry{
		seat:      targetSeat,
		expiresAt: time.Now().UTC().Add(5 * time.Minute),
	}
	inv := h.inviteBase
	inv.ReplaceToken = replaceToken
	cfg := h.cfg
	tableHostPeer := h.peerHosts[h.tableHostSeat]
	ctx := h.ctx
	h.mu.Unlock()

	if cfg.TransportMode == TransportTailnetTSNetV1 {
		mintCtx, mintCancel := context.WithTimeout(ctx, defaultTailnetRequestTimeout)
		ticketResp, err := mintTailnetJoinTicket(mintCtx, cfg, "", "auto", targetSeat)
		mintCancel()
		if err != nil {
			h.mu.Lock()
			delete(h.replaceInvites, replaceToken)
			h.mu.Unlock()
			return "", err
		}
		inv.TailnetJoinTicket = ticketResp.JoinTicket
		inv.TailnetAuthorityNode = firstNonEmpty(tableHostPeer, inv.TailnetAuthorityNode)
		inv.ExpiresAt = nonZeroTime(ticketResp.ExpiresAt, time.Now().UTC().Add(5*time.Minute)).UTC().Format(time.RFC3339)
	} else if cfg.TransportMode == TransportRelayQUICV2 {
		ticketResp, err := netrelay.MintJoinTicket(cfg.RelayURL, relayClientSecurity(cfg.RelayURL, cfg.RelaySPKIPin), netrelay.MintJoinTicketRequest{
			SessionID:      cfg.RelaySessionID,
			HostAdminToken: cfg.RelayHostAdminToken,
			PlayerName:     "",
			DesiredRole:    "auto",
			TargetSeat:     targetSeat,
		})
		if err != nil {
			h.mu.Lock()
			delete(h.replaceInvites, replaceToken)
			h.mu.Unlock()
			return "", err
		}
		inv.RelayJoinTicket = ticketResp.JoinTicket
		inv.ExpiresAt = ticketResp.ExpiresAt.UTC().Format(time.RFC3339)
	}
	return EncodeInviteKey(inv)
}

func (h *HostSession) sendEventLocked(text string) {
	if h.closed {
		return
	}
	select {
	case h.events <- text:
	default:
	}
}

func (h *HostSession) dropClientLocked(seat int, reason string) {
	c, ok := h.clients[seat]
	if !ok {
		return
	}
	name := h.slots[seat]
	delete(h.clients, seat)
	delete(h.lastPong, seat)
	delete(h.seatRate, seat)
	delete(h.seatProtocolVersions, seat)
	if !h.started {
		h.slots[seat] = ""
		delete(h.seatID, seat)
	}
	closeConnWithLog(c, "drop client")
	if reason != "" {
		if h.started {
			h.sendEventLocked(fmt.Sprintf("%s desconectou (%s). Aguardando reconexão.", name, reason))
		} else {
			h.sendEventLocked(fmt.Sprintf("%s desconectou (%s).", name, reason))
		}
	}
	if h.tableHostSeat == seat {
		// Transferência automática quando o host da mesa perde conexão.
		if _, ok := h.clients[1]; ok {
			h.transferTableHostLocked(1, "Host anterior desconectou.")
			return
		}
		for candidate := 1; candidate < h.numPlayers; candidate++ {
			if _, ok := h.clients[candidate]; ok {
				h.transferTableHostLocked(candidate, "Host anterior desconectou.")
				return
			}
		}
		h.transferTableHostLocked(0, "Host anterior desconectou.")
	}
}

func (h *HostSession) reconnectSlotLocked(sessionID string) int {
	if strings.TrimSpace(sessionID) == "" {
		return -1
	}
	for i := 1; i < len(h.slots); i++ {
		if h.seatID[i] == sessionID {
			return i
		}
	}
	return -1
}

func (h *HostSession) writeToSeatLocked(seat int, msg Message) bool {
	c, ok := h.clients[seat]
	if !ok {
		return false
	}
	if msg.ProtocolVersion == 0 {
		msg.ProtocolVersion = h.protocolVersionForSeatLocked(seat)
	}
	if err := writeMessage(c, msg); err != nil {
		h.dropClientLocked(seat, "erro de escrita")
		return false
	}
	return true
}

func (h *HostSession) writeToSeatRawLocked(seat int, msg Message) bool {
	c, ok := h.clients[seat]
	if !ok {
		return false
	}
	if msg.ProtocolVersion == 0 {
		msg.ProtocolVersion = h.protocolVersionForSeatLocked(seat)
	}
	if err := writeMessage(c, msg); err != nil {
		return false
	}
	return true
}

func (h *HostSession) broadcastLocked(msg Message) {
	var failedSeats []int
	seats := make([]int, 0, len(h.clients))
	for seat := range h.clients {
		seats = append(seats, seat)
	}
	for _, seat := range seats {
		if !h.writeToSeatRawLocked(seat, msg) {
			failedSeats = append(failedSeats, seat)
		}
	}
	for _, seat := range failedSeats {
		h.dropClientLocked(seat, "erro de escrita")
	}
	if len(failedSeats) > 0 && msg.Type != "lobby_update" {
		h.broadcastLobbyLocked()
	}
}

func (h *HostSession) broadcastLobbyLocked() {
	h.broadcastLocked(Message{
		Type:           "lobby_update",
		Variant:        h.variantLocked(),
		Slots:          append([]string{}, h.slots...),
		ConnectedSeats: h.connectedSeatsLocked(),
		HostSeat:       h.tableHostSeat,
		NumPlayers:     h.numPlayers,
	})
}

func (h *HostSession) protocolVersionForSeatLocked(seat int) int {
	if pv, ok := h.seatProtocolVersions[seat]; ok && supportsProtocolVersion(pv) {
		return pv
	}
	return protocolVersion
}

func (h *HostSession) routeHintLocked() string {
	if h.cfg.TransportMode == TransportTailnetTSNetV1 {
		return firstNonEmpty(h.inviteBase.TailnetAuthorityNode, h.peerHosts[h.tableHostSeat], h.cfg.TailnetNodeName)
	}
	return h.inviteBase.RelayAuthorityPeer
}

func (h *HostSession) acceptLoop() {
	for {
		conn, err := h.ln.Accept()
		if err != nil {
			if h.ctx.Err() == nil {
				logNetf("accept error: %v", err)
			}
			return
		}
		ip := remoteIP(conn.RemoteAddr().String())
		h.mu.Lock()
		allowed := h.allowAcceptIPLocked(ip)
		h.mu.Unlock()
		if !allowed {
			_ = writeMessage(conn, Message{Type: "error", Error: "muitas conexões, tente novamente"})
			closeConnWithLog(conn, "accept rate limited")
			continue
		}
		go h.handleConn(conn)
	}
}

func (h *HostSession) heartbeatLoop() {
	tk := time.NewTicker(h.cfg.HeartbeatInterval)
	defer tk.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-tk.C:
		}
		h.mu.Lock()
		if h.closed {
			h.mu.Unlock()
			return
		}
		now := time.Now()
		h.maybeWarnTLSExpiryLocked(now)
		var timedOutSeats []int
		var failedSeats []int
		seats := make([]int, 0, len(h.clients))
		for seat := range h.clients {
			seats = append(seats, seat)
		}
		for _, seat := range seats {
			if _, ok := h.clients[seat]; !ok {
				continue
			}
			last := h.lastPong[seat]
			if !last.IsZero() && now.Sub(last) > h.cfg.HeartbeatTimeout {
				timedOutSeats = append(timedOutSeats, seat)
				continue
			}
			if !h.writeToSeatRawLocked(seat, Message{Type: "ping", HeartbeatUnix: now.Unix()}) {
				failedSeats = append(failedSeats, seat)
			}
		}
		for _, seat := range timedOutSeats {
			h.dropClientLocked(seat, "heartbeat timeout")
		}
		for _, seat := range failedSeats {
			h.dropClientLocked(seat, "erro de escrita")
		}
		if len(timedOutSeats) > 0 || len(failedSeats) > 0 {
			h.broadcastLobbyLocked()
		}
		h.mu.Unlock()
	}
}

func (h *HostSession) relayHeartbeatLoop() {
	tk := time.NewTicker(5 * time.Minute)
	defer tk.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-tk.C:
		}
		h.mu.Lock()
		closed := h.closed
		mode := h.cfg.TransportMode
		relayURL := h.cfg.RelayURL
		pin := h.cfg.RelaySPKIPin
		sid := h.cfg.RelaySessionID
		peerID := h.cfg.RelayHostPeerID
		cred := h.cfg.RelayHostCredential
		epoch := h.epoch
		h.mu.Unlock()
		if closed || mode != TransportRelayQUICV2 || strings.TrimSpace(relayURL) == "" ||
			strings.TrimSpace(sid) == "" || strings.TrimSpace(peerID) == "" || strings.TrimSpace(cred) == "" {
			continue
		}
		_ = netrelay.Heartbeat(relayURL, relayClientSecurity(relayURL, pin), netrelay.HeartbeatRequest{
			SessionID:      sid,
			PeerID:         peerID,
			PeerCredential: cred,
			Epoch:          epoch,
		})
	}
}

func (h *HostSession) handleConn(conn net.Conn) {
	reader := newConnReader(conn)
	joinMsg, err := readMessage(conn, reader)
	if err != nil || joinMsg.Type != "join" {
		_ = writeMessage(conn, Message{Type: "error", Error: "mensagem inicial inválida"})
		closeConnWithLog(conn, "invalid join")
		return
	}

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		closeConnWithLog(conn, "host closed before join")
		return
	}
	joinMsg.ProtocolVersion = normalizeProtocolVersion(joinMsg.ProtocolVersion)
	if !supportsProtocolVersion(joinMsg.ProtocolVersion) {
		h.mu.Unlock()
		_ = writeMessage(conn, Message{Type: "error", Error: fmt.Sprintf("versão de protocolo incompatível (cliente=%d, suportado=%v)", joinMsg.ProtocolVersion, supportedProtocolVersions())})
		closeConnWithLog(conn, "protocol version mismatch")
		return
	}
	if joinMsg.Token != h.token {
		h.mu.Unlock()
		_ = writeMessage(conn, Message{Type: "error", Error: "token inválido"})
		closeConnWithLog(conn, "invalid token")
		return
	}
	name, err := normalizeName(joinMsg.Name)
	if err != nil {
		h.mu.Unlock()
		_ = writeMessage(conn, Message{Type: "error", Error: "nome inválido"})
		closeConnWithLog(conn, "invalid name")
		return
	}
	joinMsg.Name = name
	joinMsg.DesiredRole = normalizeDesiredRole(joinMsg.DesiredRole)

	slot := -1
	reconnect := false
	replacement := false
	replacementToken := ""
	var replacementEntry replaceInviteEntry
	previousSlotName := ""
	previousSessionID := ""
	hadPreviousSessionID := false
	var sessionID string
	if h.started {
		slot = h.reconnectSlotLocked(joinMsg.SessionID)
		if slot != -1 {
			if h.slots[slot] != joinMsg.Name {
				h.mu.Unlock()
				_ = writeMessage(conn, Message{Type: "error", Error: "identidade de sessão inválida"})
				closeConnWithLog(conn, "session/name mismatch")
				return
			}
			reconnect = true
		} else if joinMsg.ReplaceToken != "" {
			entry, ok := h.replaceInvites[joinMsg.ReplaceToken]
			if !ok || (!entry.expiresAt.IsZero() && time.Now().UTC().After(entry.expiresAt)) {
				if ok {
					delete(h.replaceInvites, joinMsg.ReplaceToken)
				}
				h.mu.Unlock()
				_ = writeMessage(conn, Message{Type: "error", Error: "convite de reposição inválido"})
				closeConnWithLog(conn, "invalid replacement invite")
				return
			}
			target := entry.seat
			if _, connected := h.clients[target]; connected {
				h.mu.Unlock()
				_ = writeMessage(conn, Message{Type: "error", Error: "slot já reconectado"})
				closeConnWithLog(conn, "replacement seat already connected")
				return
			}
			slot = target
			replacementToken = joinMsg.ReplaceToken
			replacementEntry = entry
			previousSlotName = h.slots[slot]
			previousSessionID, hadPreviousSessionID = h.seatID[slot]
			h.slots[slot] = joinMsg.Name
			sessionID, err = randomToken()
			if err != nil {
				h.mu.Unlock()
				_ = writeMessage(conn, Message{Type: "error", Error: "falha ao gerar sessão"})
				closeConnWithLog(conn, "replacement session id generation")
				return
			}
			h.seatID[slot] = sessionID
			replacement = true
		} else {
			h.mu.Unlock()
			_ = writeMessage(conn, Message{Type: "error", Error: "partida em andamento"})
			closeConnWithLog(conn, "join while started")
			return
		}
	} else {
		slot = h.chooseSlotLocked(joinMsg.DesiredRole)
		if slot == -1 {
			h.mu.Unlock()
			_ = writeMessage(conn, Message{Type: "error", Error: "lobby cheio"})
			closeConnWithLog(conn, "lobby full")
			return
		}
		h.slots[slot] = joinMsg.Name
		sessionID, err = randomToken()
		if err != nil {
			h.mu.Unlock()
			_ = writeMessage(conn, Message{Type: "error", Error: "falha ao gerar sessão"})
			closeConnWithLog(conn, "session id generation")
			return
		}
		h.seatID[slot] = sessionID
	}
	if old, ok := h.clients[slot]; ok && old != nil {
		closeConnWithLog(old, "replace seat connection")
	}
	h.clients[slot] = conn
	h.seatProtocolVersions[slot] = joinMsg.ProtocolVersion
	var pqCiphertext string
	if strings.TrimSpace(joinMsg.PQEncapKey) != "" {
		sharedSecret, ctB64, pqErr := encapsulateHostMLKEM768(strings.TrimSpace(joinMsg.PQEncapKey))
		if pqErr != nil {
			h.dropClientLocked(slot, "falha ML-KEM-768")
			h.mu.Unlock()
			_ = writeMessage(conn, Message{Type: "error", Error: pqErr.Error()})
			closeConnWithLog(conn, "invalid pq encap key")
			return
		}
		pqCiphertext = ctB64
		h.seatPQKey[slot] = derivePQActionKey(sharedSecret, h.token, h.seatID[slot])
		h.seatActionSeq[slot] = 0
	} else if joinMsg.ProtocolVersion >= 2 {
		h.dropClientLocked(slot, "chave ML-KEM-768 ausente")
		h.mu.Unlock()
		_ = writeMessage(conn, Message{Type: "error", Error: "chave pós-quântica obrigatória no protocolo v2"})
		closeConnWithLog(conn, "missing pq encap key in v2")
		return
	} else {
		delete(h.seatPQKey, slot)
		delete(h.seatActionSeq, slot)
	}
	if h.cfg.TransportMode == TransportTailnetTSNetV1 {
		h.peerHosts[slot] = firstNonEmpty(joinMsg.TailnetNodeName, h.seatAddressFromConnLocked(conn, joinMsg.AdvertiseHost))
	} else if h.cfg.TransportMode == TransportRelayQUICV2 {
		h.peerHosts[slot] = fmt.Sprintf("seat-%d", slot)
	} else {
		h.peerHosts[slot] = h.seatAddressFromConnLocked(conn, joinMsg.AdvertiseHost)
	}
	h.lastPong[slot] = time.Now()
	cachedState, hasCachedState := h.lastState[slot]
	if err := writeMessage(conn, Message{
		Type:            "join_ok",
		ProtocolVersion: joinMsg.ProtocolVersion,
		Assigned:        slot,
		NumPlayers:      h.numPlayers,
		Started:         h.started,
		Variant:         h.variantLocked(),
		Slots:           append([]string{}, h.slots...),
		ConnectedSeats:  h.connectedSeatsLocked(),
		HostSeat:        h.tableHostSeat,
		SessionID:       h.seatID[slot],
		PQCiphertext:    pqCiphertext,
	}); err != nil {
		if replacement {
			h.slots[slot] = previousSlotName
			if hadPreviousSessionID {
				h.seatID[slot] = previousSessionID
			} else {
				delete(h.seatID, slot)
			}
			if replacementToken != "" {
				h.replaceInvites[replacementToken] = replacementEntry
			}
		}
		h.dropClientLocked(slot, "falha no handshake")
		h.mu.Unlock()
		closeConnWithLog(conn, "join ack failure")
		return
	}
	if replacementToken != "" {
		delete(h.replaceInvites, replacementToken)
	}
	if reconnect {
		for tok, entry := range h.replaceInvites {
			if entry.seat == slot {
				delete(h.replaceInvites, tok)
			}
		}
	}
	if h.started && (reconnect || replacement) {
		if err := writeMessage(conn, Message{
			Type:            "game_start",
			ProtocolVersion: joinMsg.ProtocolVersion,
			Variant:         h.variantLocked(),
			Slots:           append([]string{}, h.slots...),
			ConnectedSeats:  h.connectedSeatsLocked(),
			HostSeat:        h.tableHostSeat,
			NumPlayers:      h.numPlayers,
		}); err != nil {
			h.dropClientLocked(slot, "falha ao sinalizar início da partida")
			h.mu.Unlock()
			closeConnWithLog(conn, "reconnect game_start sync failure")
			return
		}
	}
	if (reconnect || replacement) && hasCachedState {
		snap := cloneSnapshot(cachedState)
		if replacement {
			if snap.Players != nil && slot >= 0 && slot < len(snap.Players) {
				snap.Players[slot].Name = joinMsg.Name
			}
		}
		if err := writeMessage(conn, Message{
			Type:                  "game_state",
			ProtocolVersion:       joinMsg.ProtocolVersion,
			State:                 &snap,
			HostSeat:              h.tableHostSeat,
			HandoffPort:           h.handoffPort,
			Epoch:                 h.epoch,
			AuthorityFingerprint:  h.inviteBase.Fingerprint,
			RouteHint:             h.routeHintLocked(),
			RelayHostAdminToken:   h.cfg.RelayHostAdminToken,
			TailnetCoordinatorURL: h.inviteBase.TailnetCoordinatorURL,
			TailnetControlURL:     h.inviteBase.TailnetControlURL,
			TailnetSessionID:      h.inviteBase.TailnetSessionID,
			TailnetAuthorityNode:  h.routeHintLocked(),
			TailnetServicePort:    h.inviteBase.TailnetServicePort,
			TailnetHostAdminToken: h.cfg.TailnetHostAdminToken,
		}); err != nil {
			h.dropClientLocked(slot, "falha ao sincronizar estado")
			h.mu.Unlock()
			closeConnWithLog(conn, "reconnect state sync failure")
			return
		}
	}
	if !h.started {
		h.broadcastLobbyLocked()
		h.sendEventLocked(fmt.Sprintf("%s entrou no slot %d.", joinMsg.Name, slot+1))
	} else if replacement {
		h.broadcastLobbyLocked()
		h.sendEventLocked(fmt.Sprintf("%s entrou no slot %d como substituto (CPU provisório removido).", joinMsg.Name, slot+1))
		h.broadcastLocked(Message{Type: "system", Text: fmt.Sprintf("%s assumiu o slot %d.", joinMsg.Name, slot+1)})
	} else {
		h.broadcastLobbyLocked()
		h.sendEventLocked(fmt.Sprintf("%s reconectou no slot %d.", joinMsg.Name, slot+1))
	}
	h.mu.Unlock()

	for {
		select {
		case <-h.ctx.Done():
			return
		default:
		}
		msg, err := readMessage(conn, reader)
		if err != nil {
			break
		}
		switch msg.Type {
		case "chat":
			text, err := h.chatGuard.CheckAndRecord(fmt.Sprintf("seat:%d", slot), msg.Text)
			if err != nil {
				h.SendSystemToSeat(slot, err.Error())
				continue
			}
			h.mu.Lock()
			from := chatguard.SanitizeName(h.slots[slot])
			h.broadcastLocked(Message{Type: "chat", Name: from, Text: text})
			h.sendEventLocked(fmt.Sprintf("[chat] %s: %s", from, text))
			h.mu.Unlock()
		case "game_action":
			h.mu.Lock()
			allowed := h.allowSeatMessageLocked(slot, "action")
			pqKey := h.seatPQKey[slot]
			lastSeq := h.seatActionSeq[slot]
			h.mu.Unlock()
			if !allowed {
				h.SendSystemToSeat(slot, "Rate limit de ações excedido.")
				continue
			}
			if err := validateGameAction(msg.Action, msg.CardIndex); err != nil {
				h.SendSystemToSeat(slot, "Ação inválida.")
				continue
			}
			if len(pqKey) > 0 {
				if msg.ActionSeq <= lastSeq || !verifyPQActionTag(pqKey, slot, msg.ActionSeq, msg.Action, msg.CardIndex, msg.FaceDown, msg.PQAuthTag) {
					h.SendSystemToSeat(slot, "Ação rejeitada: falha na autenticação pós-quântica.")
					h.mu.Lock()
					h.sendEventLocked(fmt.Sprintf("[anticheat] ação rejeitada do slot %d (MAC/seq PQ inválido)", slot+1))
					h.mu.Unlock()
					continue
				}
				h.mu.Lock()
				if h.clients[slot] == conn && msg.ActionSeq > h.seatActionSeq[slot] {
					h.seatActionSeq[slot] = msg.ActionSeq
				}
				h.mu.Unlock()
			}
			h.mu.Lock()
			started := h.started && !h.closed
			h.mu.Unlock()
			if !started {
				continue
			}
			action := ClientAction{Seat: slot, Action: msg.Action, CardIndex: msg.CardIndex, FaceDown: msg.FaceDown}
			select {
			case h.actions <- action:
			case <-time.After(2 * time.Second):
				h.SendSystemToSeat(slot, "Host congestionado: ação não processada a tempo.")
				h.mu.Lock()
				h.sendEventLocked(fmt.Sprintf("[warn] ação descartada por timeout do slot %d", slot+1))
				h.mu.Unlock()
			}
		case "host_vote":
			h.mu.Lock()
			allowed := h.allowSeatMessageLocked(slot, "control")
			if !allowed {
				h.mu.Unlock()
				h.SendSystemToSeat(slot, "Rate limit de controle excedido.")
				continue
			}
			err := h.castHostVoteLocked(slot, msg.HostCandidate)
			h.mu.Unlock()
			if err != nil {
				h.SendSystemToSeat(slot, "Voto inválido: "+err.Error())
			}
		case "partner_signal":
			h.mu.Lock()
			allowed := h.allowSeatMessageLocked(slot, "control")
			started := h.started && !h.closed
			h.mu.Unlock()
			if !allowed || !started {
				continue
			}
			select {
			case h.actions <- ClientAction{Seat: slot, Action: "signal", Signal: msg.Signal}:
			default:
			}
		case "rematch_vote":
			h.mu.Lock()
			allowed := h.allowSeatMessageLocked(slot, "control")
			started := h.started && !h.closed
			h.mu.Unlock()
			if !allowed || !started {
				continue
			}
			select {
			case h.actions <- ClientAction{Seat: slot, Action: "rematch"}:
			default:
			}
		case "invite_request":
			h.mu.Lock()
			allowed := h.allowSeatMessageLocked(slot, "control")
			h.mu.Unlock()
			if !allowed {
				h.SendSystemToSeat(slot, "Rate limit de controle excedido.")
				continue
			}
			key, err := h.createReplacementInvite(slot, msg.TargetSeat)
			h.mu.Lock()
			if err != nil {
				h.writeToSeatLocked(slot, Message{Type: "system", Text: "Falha ao gerar convite: " + err.Error()})
				h.mu.Unlock()
				continue
			}
			h.writeToSeatLocked(slot, Message{
				Type:       "replacement_invite",
				TargetSeat: msg.TargetSeat,
				InviteKey:  key,
			})
			h.mu.Unlock()
		case "ping":
			h.mu.Lock()
			h.lastPong[slot] = time.Now()
			h.writeToSeatLocked(slot, Message{Type: "pong", HeartbeatUnix: time.Now().Unix()})
			h.mu.Unlock()
		case "pong":
			h.mu.Lock()
			h.lastPong[slot] = time.Now()
			h.mu.Unlock()
		}
	}

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		closeConnWithLog(conn, "disconnect after host close")
		return
	}
	current, ok := h.clients[slot]
	if !ok || current != conn {
		h.mu.Unlock()
		closeConnWithLog(conn, "stale connection")
		return
	}
	name = h.slots[slot]
	h.dropClientLocked(slot, "conexão perdida")
	h.broadcastLobbyLocked()
	if !h.started {
		h.sendEventLocked(fmt.Sprintf("%s saiu da sessão.", name))
	}
	h.mu.Unlock()
}

func (h *HostSession) SendHostChat(text string) error {
	clean, err := h.chatGuard.CheckAndRecord("seat:0", text)
	if err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return errors.New("sessão encerrada")
	}
	from := chatguard.SanitizeName(h.hostName)
	h.broadcastLocked(Message{Type: "chat", Name: from, Text: clean})
	h.sendEventLocked(fmt.Sprintf("[chat] %s: %s", from, clean))
	return nil
}

func (h *HostSession) SendSystem(text string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.broadcastLocked(Message{Type: "system", Text: text})
	h.sendEventLocked("[system] " + text)
}

func (h *HostSession) SendSystemToSeat(seat int, text string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	ok := h.writeToSeatLocked(seat, Message{Type: "system", Text: text})
	if !ok {
		h.broadcastLobbyLocked()
	}
}

func (h *HostSession) SendGameStateToSeat(seat int, state Message) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	if state.Type == "game_state" {
		if state.ProtocolVersion == 0 {
			state.ProtocolVersion = h.protocolVersionForSeatLocked(seat)
		}
		state.HostSeat = h.tableHostSeat
		state.HandoffPort = h.handoffPort
		state.Epoch = h.epoch
		state.AuthorityFingerprint = h.inviteBase.Fingerprint
		state.RouteHint = h.routeHintLocked()
		state.RelayHostAdminToken = h.cfg.RelayHostAdminToken
		state.TailnetCoordinatorURL = h.inviteBase.TailnetCoordinatorURL
		state.TailnetControlURL = h.inviteBase.TailnetControlURL
		state.TailnetSessionID = h.inviteBase.TailnetSessionID
		state.TailnetAuthorityNode = h.routeHintLocked()
		state.TailnetServicePort = h.inviteBase.TailnetServicePort
		state.TailnetHostAdminToken = h.cfg.TailnetHostAdminToken
		state.PeerHosts = make(map[int]string, len(h.peerHosts))
		for k, v := range h.peerHosts {
			state.PeerHosts[k] = v
		}
		state.SeatSessionIDs = make(map[int]string, len(h.seatID))
		for k, v := range h.seatID {
			state.SeatSessionIDs[k] = v
		}
		state.TLSSeed = h.tlsSeed
		if state.FullState != nil {
			full := trimSnapshotForFailover(*state.FullState)
			state.FullState = &full
		}
		if state.State != nil {
			origState := *state.State
			state.State = nil
			envelopeBytes := 2048
			if b, merr := json.Marshal(state); merr == nil {
				envelopeBytes = len(b) + 128
			}
			budget := scannerMaxBuffer - envelopeBytes
			if budget < 2048 {
				budget = 2048
			}
			snap := trimSnapshotForWire(origState, budget)
			h.lastState[seat] = snap
			state.State = &snap
		}
	}
	ok := h.writeToSeatLocked(seat, state)
	if !ok {
		h.broadcastLobbyLocked()
	}
}
